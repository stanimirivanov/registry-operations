"""Rehearse the same ORAS copy and readback path against independent OCI stores."""

import base64
import hashlib
import json
import os
import subprocess
import tempfile
import unittest
from importlib.resources import files
from pathlib import Path
from unittest.mock import patch

from perfeng_promotion import Oras, promote

BASE = "ghcr.io/stanimirivanov/registry-qualification-a"
RETAINED = BASE + "-retained"
MANIFEST = "application/vnd.oci.image.manifest.v1+json"
EMPTY = "application/vnd.oci.empty.v1+json"
BUNDLE = "application/vnd.dev.sigstore.bundle.v0.3+json"


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def descriptor(media, data):
    return {"mediaType": media, "digest": digest(data), "size": len(data)}


def wire(value):
    return json.dumps(value, separators=(",", ":")).encode()


class Layout:
    """Create OCI content for registry-independent fault injection."""

    def __init__(self, path):
        self.path = path
        (path / "blobs/sha256").mkdir(parents=True)
        (path / "oci-layout").write_bytes(wire({"imageLayoutVersion": "1.0.0"}))
        self.roots = []
        self.index()

    def index(self):
        (self.path / "index.json").write_bytes(
            wire({"schemaVersion": 2, "manifests": self.roots})
        )

    def blob(self, media, content):
        item = descriptor(media, content)
        (self.path / "blobs/sha256" / item["digest"][7:]).write_bytes(content)
        return item

    def manifest(self, config, layers, **extra):
        data = wire(
            dict(
                schemaVersion=2,
                mediaType=MANIFEST,
                config=config,
                layers=layers,
                **extra,
            )
        )
        item = self.blob(MANIFEST, data)
        self.roots.append(item)
        self.index()
        return item


class LayoutStore(Oras):
    options = ("--oci-layout",)
    copy_options = ("--from-oci-layout", "--to-oci-layout")

    def __init__(self, packages):
        self.packages = packages

    def endpoint(self, package):
        return str(self.packages[package])


class ReadDeadlineTests(unittest.TestCase):
    def test_stalled_response_is_refused_and_child_is_reaped(self):
        with tempfile.TemporaryDirectory() as work:
            for close_output in (False, True):
                with self.subTest(close_output=close_output):
                    pid_file = Path(work) / "pid"
                    command = Path(work) / "oras"
                    command.write_text(
                        "#!/usr/bin/python3\n"
                        "import os, time\n"
                        f"open({str(pid_file)!r}, 'w').write(str(os.getpid()))\n"
                        "os.write(1, b'x')\n"
                        + ("os.close(1)\n" if close_output else "")
                        + "time.sleep(2)\n"
                    )
                    command.chmod(0o700)
                    reader = Oras()
                    reader.read_timeout = 0.3
                    with (
                        patch.dict(os.environ, PATH=work),
                        self.assertRaises(TimeoutError),
                    ):
                        reader.read(BASE + "/releases", "blob", digest(b"x"), 1)
                    with self.assertRaises(ChildProcessError):
                        os.waitpid(int(pid_file.read_text()), os.WNOHANG)


class PromotionTests(unittest.TestCase):
    def setUp(self):
        work = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.packages = {
            prefix + "/" + name: work / (prefix.split("/")[-1] + "-" + name)
            for prefix in (BASE, RETAINED)
            for name in ("argo", "releases")
        }
        self.store = LayoutStore(self.packages)
        layouts = {key: Layout(path) for key, path in self.packages.items()}
        argo = layouts[BASE + "/argo"]
        self.releases = layouts[BASE + "/releases"]
        self.empty = self.releases.blob(EMPTY, b"{}")
        if "PERFENG_QUALIFICATION_LAYOUT" in os.environ:
            # Exercise the actual independently built producer graph and statement.
            source = Path(os.environ["PERFENG_QUALIFICATION_LAYOUT"])
            fixture = json.loads(
                files("perfeng_promotion").joinpath("fixture.json").read_bytes()
            )
            self.selected = fixture["descriptor"]
            self.statement = fixture["statement"]
            for row in json.loads((source / "index.json").read_bytes())["manifests"]:
                role = "releases" if row["digest"] == self.selected else "argo"
                subprocess.check_output(
                    [
                        "oras",
                        "cp",
                        "--from-oci-layout",
                        "--to-oci-layout",
                        str(source) + "@" + row["digest"],
                        str(self.packages[BASE + "/" + role])
                        + ":source-"
                        + row["digest"][7:],
                    ]
                )
            self.installer = descriptor(
                MANIFEST, (source / "descriptor.json").read_bytes()
            )
            # ORAS added the installer at the destination; preserve it in the layout index.
            self.releases.roots = json.loads(
                (self.releases.path / "index.json").read_bytes()
            )["manifests"]
        else:
            empty = argo.blob(EMPTY, b"{}")
            refs = {}
            for role in ("workload", "enrollment"):
                ref = argo.manifest(
                    empty,
                    [
                        argo.blob(
                            "application/vnd.oci.image.layer.v1.tar+gzip", role.encode()
                        )
                    ],
                )
                refs[role] = RETAINED + "/argo@" + ref["digest"]
            self.installer = self.releases.manifest(
                self.releases.blob(
                    "application/vnd.perfeng.release.config.v2+json", wire(refs)
                ),
                [
                    self.releases.blob(
                        "application/vnd.oci.image.layer.v1.tar+gzip", b"installer"
                    )
                ],
            )
            self.selected = self.installer["digest"]
            self.statement = {
                "subject": [
                    {
                        "name": RETAINED + "/releases",
                        "digest": {"sha256": self.selected[7:]},
                    }
                ]
            }
        self.fixture = {"descriptor": self.selected, "statement": self.statement}
        self.proof = self.provenance(self.statement)

    def provenance(self, statement, **changes):
        checkpoint = {"inclusionProof": {"checkpoint": {"envelope": "test"}}}
        bundle = wire(
            {
                "verificationMaterial": {"tlogEntries": [checkpoint]},
                "dsseEnvelope": {
                    "payloadType": "application/vnd.in-toto+json",
                    "payload": base64.b64encode(wire(statement)).decode(),
                },
            }
        )
        fields = {"subject": self.installer, "artifactType": BUNDLE, **changes}
        return self.releases.manifest(
            self.empty, [self.releases.blob(BUNDLE, bundle)], **fields
        )["digest"]

    def promote(self, proof=None, verifier=lambda document, signature: None):
        return promote(
            self.selected, proof or self.proof, self.fixture, self.store, verifier
        )

    def assert_empty(self):
        for name in ("argo", "releases"):
            self.assertEqual(self.store.tags(RETAINED + "/" + name), set())

    def test_reader_refuses_a_document_larger_than_its_declared_size(self):
        with self.assertRaisesRegex(ValueError, "exceeds synthetic fixture budget"):
            self.store.read(BASE + "/releases", "manifest", self.selected, 1)

    def test_promotes_the_four_exact_roots_and_can_repeat(self):
        refs = self.promote()
        self.assertEqual(refs["installer"], RETAINED + "/releases@" + self.selected)
        self.assertEqual(refs["provenance"], RETAINED + "/releases@" + self.proof)
        self.assertEqual(
            set(refs), {"installer", "provenance", "enrollment", "workload"}
        )
        self.assertEqual(self.promote(), refs)

    def test_refuses_unreviewed_digest_before_any_registry_access(self):
        with self.assertRaisesRegex(ValueError, "reviewed synthetic"):
            promote("sha256:" + "2" * 64, self.proof, self.fixture, None, None)

    def test_mixed_subject_wrong_materials_and_bad_signature_leave_destination_empty(
        self,
    ):
        for proof in (
            self.provenance(self.statement, subject=self.empty),
            self.provenance({"wrong": "materials"}),
        ):
            with self.assertRaises(ValueError):
                self.promote(proof)
            self.assert_empty()

        def invalid(document, signature):
            raise ValueError("untrusted signer")

        with self.assertRaisesRegex(ValueError, "untrusted signer"):
            self.promote(verifier=invalid)
        self.assert_empty()

    def test_missing_retained_blob_cannot_report_success(self):
        original = self.store.copy

        def lose_blob(source, value, destination, tag):
            original(source, value, destination, tag)
            if tag.endswith("-provenance"):
                blobs = self.packages[RETAINED + "/releases"] / "blobs/sha256"
                manifest = json.loads((blobs / value[7:]).read_bytes())
                (blobs / manifest["layers"][0]["digest"][7:]).unlink()

        self.store.copy = lose_blob
        with self.assertRaises((ValueError, subprocess.CalledProcessError)):
            self.promote()

    def test_retry_after_interruption_and_reject_conflicting_existing_proof(self):
        original = self.store.copy

        def interrupt(source, value, destination, tag):
            if tag.endswith("-installer"):
                raise OSError("interrupted")
            original(source, value, destination, tag)

        self.store.copy = interrupt
        with self.assertRaisesRegex(OSError, "interrupted"):
            self.promote()
        self.assertEqual(len(self.store.tags(RETAINED + "/argo")), 2)
        self.store.copy = original
        self.promote()
        # Bind the proof tag to a different *valid* object to force a retention conflict.
        target = self.selected.replace(":", "-") + "-provenance"
        original(BASE + "/releases", self.selected, RETAINED + "/releases", target)
        with self.assertRaisesRegex(ValueError, "conflicts"):
            self.promote()
        self.assertEqual(
            self.store.resolve(RETAINED + "/releases", target), self.selected
        )
