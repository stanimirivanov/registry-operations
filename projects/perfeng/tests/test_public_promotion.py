"""Exercise the public writer and recovery using two disposable OCI stores."""

import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

import pytest
from test_promotion import Layout, digest

from perfeng_promotion import _ghcr
from perfeng_promotion._checkout import PACKAGE
from perfeng_promotion._public import PublicStore, promote_checkout, validate_versions

ARGO = PACKAGE + "/argo"
RELEASES = PACKAGE + "/releases"
IDS = {ARGO: "1", RELEASES: "2"}


def row(value, tags):
    return {"name": value, "metadata": {"container": {"tags": tags}}}


@pytest.mark.parametrize("tags", [[], ["unrelated"]])
def test_unrelated_version_blocks_copy(tags):
    with pytest.raises(ValueError, match="unexpected version"):
        validate_versions([row(digest(b"foreign"), tags)], {digest(b"approved"): "tag"})


class Disposable(PublicStore):
    options = ("--oci-layout",)
    manifest_options = ()

    def __init__(self, base):
        self.base = base
        self.writes = []

    def endpoint(self, package):
        return str(self.base / package.split("/")[-1])

    def catalog(self, package):
        roots = json.loads((Path(self.endpoint(package)) / "index.json").read_bytes())[
            "manifests"
        ]
        versions = {}
        for root in roots:
            tags = versions.setdefault(root["digest"], [])
            tag = root.get("annotations", {}).get("org.opencontainers.image.ref.name")
            if tag:
                tags.append(tag)
        return {"id": int(IDS[package]), "visibility": "private"}, [
            row(v, t) for v, t in versions.items()
        ]

    def push(self, package, item, data, tag=None):
        self.writes.append((package, item["digest"], tag))
        super().push(package, item, data, tag)


@pytest.fixture
def stores(tmp_path):
    for package in IDS:
        Layout(tmp_path / package.split("/")[-1])
    return Disposable(tmp_path)


def test_lost_acknowledgement_resumes_from_destination(request, stores, monkeypatch):
    if "PERFENG_PUBLIC_LAYOUT" in os.environ:
        source = Path(os.environ["PERFENG_PUBLIC_LAYOUT"])
        proof = Path(os.environ["PERFENG_PUBLIC_PROOF"]).read_bytes()
    else:
        layout, _, proof = request.getfixturevalue("checkout")
        source = layout.path

    def interrupt(package, item, data, tag=None):
        Disposable.push(stores, package, item, data, tag)
        if tag and tag.endswith("-workload"):
            raise ConnectionError("lost final Argo acknowledgement")

    monkeypatch.setattr(stores, "push", interrupt)
    with pytest.raises(ConnectionError, match="acknowledgement"):
        promote_checkout(source, proof, IDS, stores, stores.catalog)
    assert {package for package, _, _ in stores.writes} == {ARGO}
    assert [len(stores.catalog(p)[1]) for p in IDS] == [2, 0]

    resumed = Disposable(stores.base)
    result = promote_checkout(source, proof, IDS, resumed, resumed.catalog)
    assert result["packages"] == {ARGO: 5, RELEASES: 6}
    assert len(result["copied"]) == 2
    assert {package for package, _, _ in resumed.writes} == {RELEASES}
    fresh = Disposable(stores.base)
    for verify_only in (False, True):
        assert (
            promote_checkout(
                source, proof, IDS, fresh, fresh.catalog, verify_only=verify_only
            )["copied"]
            == []
        )
    assert fresh.writes == []


@pytest.mark.parametrize("conflict", ["untagged", "identity", "public", "unavailable"])
def test_second_package_conflict_prevents_first_write(checkout, stores, conflict):
    layout, _, proof = checkout

    def catalog(package):
        meta, rows = stores.catalog(package)
        if package == RELEASES:
            if conflict == "untagged":
                rows.append(row(digest(b"unknown"), []))
            elif conflict == "identity":
                meta["id"] += 1
            elif conflict == "public":
                meta["visibility"] = "public"
            else:
                return None, []
        return meta, rows

    with pytest.raises(ValueError):
        promote_checkout(layout.path, proof, IDS, stores, catalog)
    assert not stores.writes


@pytest.mark.parametrize("destination", [ARGO, RELEASES])
@pytest.mark.parametrize("state", ["absent", "public", "complete-public"])
def test_private_staging_refuses_either_destination_before_any_push(
    checkout, stores, destination, state, tmp_path
):
    layout, _, proof = checkout
    if state == "complete-public":
        # Only the public package is already complete. The other package needs writes.
        reference = Disposable(tmp_path / "reference")
        for package in IDS:
            Layout(Path(reference.endpoint(package)))
        promote_checkout(layout.path, proof, IDS, reference, reference.catalog)
        shutil.copytree(
            reference.endpoint(destination),
            stores.endpoint(destination),
            dirs_exist_ok=True,
        )

    def catalog(package):
        meta, rows = stores.catalog(package)
        if package == destination:
            if state == "absent":
                return None, []
            meta["visibility"] = "public"
        return meta, rows

    reason = (
        "reviewed package missing or inaccessible"
        if state == "absent"
        else "staging requires a private package"
    )
    with pytest.raises(ValueError, match=f"{destination}: {reason}"):
        promote_checkout(layout.path, proof, IDS, stores, catalog)
    assert stores.writes == []


@pytest.mark.parametrize("flag", ["--argo-id", "--releases-id"])
def test_cli_rejects_absent_instead_of_a_reviewed_id(flag):
    args = {"--argo-id": "1", "--releases-id": "2"}
    args[flag] = "absent"
    result = subprocess.run(
        [
            sys.executable,
            "-I",
            "-m",
            "perfeng_promotion",
            "--promote-checkout",
            ".",
            "--argo-id",
            args["--argo-id"],
            "--releases-id",
            args["--releases-id"],
        ],
        input=b"",
        capture_output=True,
        check=False,
    )
    assert result.returncode == 2
    assert flag.encode() in result.stderr


def test_ghcr_counts_all_pages_and_rejects_incomplete_listing(monkeypatch):
    meta = {
        "id": 1,
        "name": "perfeng-deploy/argo",
        "package_type": "container",
        "owner": {"login": "stanimirivanov"},
        "visibility": "private",
        "version_count": 2,
    }

    def metadata(args, **kwargs):
        assert args[-1].endswith("perfeng-deploy%2Fargo")
        return subprocess.CompletedProcess(
            args, 0, b"HTTP/2.0 200 OK\r\n\r\n" + json.dumps(meta).encode()
        )

    def pages(*args):
        assert "--paginate" in args and "--slurp" in args and "state=active" in args[-1]
        return json.dumps([[row(digest(b"a"), ["a"])], [row(digest(b"b"), [])]])

    monkeypatch.setattr(_ghcr.subprocess, "run", metadata)
    monkeypatch.setattr(_ghcr, "run", pages)
    assert len(_ghcr.catalog(ARGO)[1]) == 2
    meta["version_count"] = 3
    with pytest.raises(ValueError, match="inventory"):
        _ghcr.catalog(ARGO)


@pytest.mark.parametrize("status,expected", [(404, True), (403, False), (500, False)])
def test_ghcr_does_not_treat_api_failure_as_absence(monkeypatch, status, expected):
    def metadata(args, **kwargs):
        return subprocess.CompletedProcess(
            args, 1, f"HTTP/2.0 {status} Error\n\n{{}}".encode()
        )

    monkeypatch.setattr(_ghcr.subprocess, "run", metadata)
    if expected:
        assert _ghcr.catalog(ARGO) == (None, [])
    else:
        with pytest.raises(ValueError):
            _ghcr.catalog(ARGO)


def test_enroll_sends_only_the_receipted_bundle_to_operations(monkeypatch):
    import base64

    from perfeng_promotion import _checkout

    proof = b"reviewed proof"
    monkeypatch.setattr(_checkout, "PROOF", digest(proof))
    calls = []

    def enroll(args, **kwargs):
        calls.append((args, kwargs["input"]))

    monkeypatch.setattr(_checkout.subprocess, "run", enroll)
    with pytest.raises(ValueError, match="Operations receipt"):
        _checkout.enroll_proof(b"other")
    assert not calls
    _checkout.enroll_proof(proof)
    assert calls == [
        (
            [
                "gh",
                "secret",
                "set",
                "PERFENG_CHECKOUT_PROOF_B64",
                "--repo",
                "stanimirivanov/registry-operations",
                "--env",
                "perfeng-public-promotion",
            ],
            base64.b64encode(proof),
        )
    ]


@pytest.mark.skipif(
    "PERFENG_TEST_REGISTRY_PORT" not in os.environ,
    reason="requires disposable loopback registry",
)
def test_registry_transport_and_referrer(checkout):
    """Run the actual ORAS remote transport. Only the GHCR catalog is substituted."""
    import uuid

    port = int(os.environ["PERFENG_TEST_REGISTRY_PORT"])
    namespace = f"127.0.0.1:{port}/test-{uuid.uuid4().hex}"

    class Registry(PublicStore):
        options = ("--plain-http",)

        def endpoint(self, package):
            return namespace + "/" + package.rsplit("/", 1)[1]

    store = Registry()

    def catalog(package):
        return (
            {"id": int(IDS[package]), "visibility": "private"},
            [row(store.resolve(package, t), [t]) for t in store.tags(package)],
        )

    layout, roots, proof = checkout
    # Provision one approved version in each disposable repository before staging.
    prefix = roots["installer"]["digest"].replace(":", "-")
    for package, role in [(ARGO, "enrollment"), (RELEASES, "installer")]:
        subprocess.run(
            [
                "oras",
                "cp",
                "--from-oci-layout",
                "--to-plain-http",
                f"{layout.path}@{roots[role]['digest']}",
                f"{store.endpoint(package)}:{prefix}-{role}",
            ],
            check=True,
            timeout=90,
        )
    assert promote_checkout(layout.path, proof, IDS, store, catalog)["packages"] == {
        ARGO: 5,
        RELEASES: 6,
    }
    assert promote_checkout(layout.path, proof, IDS, store, catalog)["copied"] == []
    from perfeng_promotion._public import APPROVED_PROOF_MANIFEST

    # Installation resolves the approved proof by digest, even on a registry
    # without subject discovery. Check the stored OCI subject and layer.
    raw = store.read(RELEASES, "manifest", APPROVED_PROOF_MANIFEST, 4096)
    manifest = json.loads(raw)
    assert manifest["subject"] == roots["installer"]
    assert manifest["layers"][0]["digest"] == digest(proof)


def test_changed_proof_manifest_cannot_start_copy(checkout, stores, monkeypatch):
    from perfeng_promotion import _public

    layout, _, proof = checkout
    monkeypatch.setattr(_public, "APPROVED_PROOF_MANIFEST", digest(b"another envelope"))
    with pytest.raises(ValueError, match="changed proof manifest"):
        promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    assert not stores.writes


def test_read_only_route_refuses_incomplete_pair_without_writing(checkout, stores):
    layout, _, proof = checkout
    with pytest.raises(ValueError, match="verification-only"):
        promote_checkout(
            layout.path, proof, IDS, stores, stores.catalog, verify_only=True
        )
    assert not stores.writes


def test_read_only_verification_between_visibility_changes(checkout, stores):
    layout, _, proof = checkout
    promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    stores.writes.clear()

    def catalog(package):
        meta, rows = stores.catalog(package)
        if package == ARGO:
            meta["visibility"] = "public"
        return meta, rows

    result = promote_checkout(
        layout.path, proof, IDS, stores, catalog, verify_only=True
    )
    assert result == {
        "status": "verified",
        "copied": [],
        "packages": {ARGO: 5, RELEASES: 6},
    }
    assert stores.writes == []


def test_resume_refuses_corrupt_stored_layer(checkout, stores):
    layout, roots, proof = checkout
    promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    blobs = Path(stores.endpoint(ARGO)) / "blobs/sha256"
    root = json.loads((blobs / roots["workload"]["digest"][7:]).read_bytes())
    layer = blobs / root["layers"][0]["digest"][7:]
    layer.chmod(0o600)
    layer.write_bytes(b"x" * layer.stat().st_size)
    stores.writes.clear()
    with pytest.raises(ValueError):
        promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    assert not stores.writes


def test_approved_digest_with_foreign_alias_refused():
    value = digest(b"approved")
    with pytest.raises(ValueError, match="unexpected tag"):
        validate_versions([row(value, ["unreviewed"])], {value: "approved"})


def test_pinned_marker_requires_retirement_before_visibility(
    checkout, stores, tmp_path
):
    layout, _, proof = checkout
    marker = "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b"
    (tmp_path / "marker.txt").write_bytes(
        b"Operations disposable GHCR provisioning probe for issue 68.\n"
    )
    for package in IDS:
        subprocess.run(
            [
                "oras",
                "push",
                "--oci-layout",
                "--artifact-type",
                "application/vnd.perfeng.provisioning-probe.v1",
                "--annotation",
                "org.opencontainers.image.created=2026-12-09T19:23:46Z",
                stores.endpoint(package) + ":provisioning-marker",
                "marker.txt:text/plain",
            ],
            cwd=tmp_path,
            check=True,
        )
        assert stores.resolve(package, "provisioning-marker") == marker
    result = promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    assert result["status"] == "retire-marker"
    assert result["packages"] == {ARGO: 5, RELEASES: 6}
    stores.writes.clear()
    retry = promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
    assert retry == {**result, "copied": []}
    remaining = set(IDS)
    for package, package_id in IDS.items():
        retry = promote_checkout(layout.path, proof, IDS, stores, stores.catalog)
        assert set(retry["retire"]) == remaining
        remaining.remove(package)
        with pytest.raises(ValueError, match="unexpected version"):
            promote_checkout(
                layout.path, proof, IDS, stores, stores.catalog, verify_only=True
            )
        receipt = result["retire"][package]
        assert receipt["packageId"] == package_id
        assert receipt["markerDigest"] == marker
        assert (
            stores.resolve(package, receipt["checkoutTag"])
            == receipt["checkoutDigest"]
            != marker
        )
        subprocess.run(
            [
                "oras",
                "manifest",
                "delete",
                "--force",
                "--oci-layout",
                stores.endpoint(package) + "@" + marker,
            ],
            check=True,
        )
    assert (
        promote_checkout(
            layout.path, proof, IDS, stores, stores.catalog, verify_only=True
        )["status"]
        == "verified"
    )
    assert stores.writes == []


@pytest.mark.parametrize("tags", [[], ["other"], ["provisioning-marker", "extra"]])
def test_malformed_provisioning_marker_blocks_both_packages(checkout, stores, tags):
    layout, _, proof = checkout

    def catalog(package):
        meta, rows = stores.catalog(package)
        if package == RELEASES:
            rows.append(
                row(
                    "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b",
                    tags,
                )
            )
        return meta, rows

    with pytest.raises(ValueError, match="tag"):
        promote_checkout(layout.path, proof, IDS, stores, catalog)
    assert stores.writes == []


@pytest.mark.parametrize(
    "damage", [None, "missing-prior", "wrong-id", "foreign-version"]
)
def test_append_retains_prior_tags_and_resumes(checkout, stores, monkeypatch, damage):
    from perfeng_promotion import _public

    layout, roots, proof = checkout
    monkeypatch.setattr(
        _public, "APPEND_SELECTION", (roots["installer"]["digest"], digest(proof))
    )
    monkeypatch.setattr(_public, "APPEND_PROOF", _public.APPROVED_PROOF_MANIFEST)
    ids = {ARGO: "17786824", RELEASES: "17786830"}
    historical = {}
    for package in ids:
        historical[package] = {
            f"sha256-{installer}-{role}": d
            for installer, prior in _public.PRIOR_RELEASES.items()
            for d, role in prior[package.rsplit("/", 1)[1]].items()
        }
    assert all(len(tags) == 4 for tags in historical.values())
    tags, resolve = stores.tags, stores.resolve
    monkeypatch.setattr(stores, "tags", lambda p: tags(p) | historical[p].keys())
    monkeypatch.setattr(
        stores, "resolve", lambda p, t: historical[p].get(t) or resolve(p, t)
    )

    def catalog(package):
        _, rows = stores.catalog(package)
        rows.extend(row(d, [tag]) for tag, d in historical[package].items())
        info = {"id": ids[package], "visibility": "public"}
        if package == RELEASES:
            if damage == "missing-prior":
                rows.pop()
            elif damage == "wrong-id":
                info["id"] = "999"
            elif damage == "foreign-version":
                rows.append(row(digest(b"foreign"), []))
        return info, rows

    if damage:
        with pytest.raises(ValueError):
            promote_checkout(layout.path, proof, ids, stores, catalog, append=True)
        assert not stores.writes
        return
    result = promote_checkout(layout.path, proof, ids, stores, catalog, append=True)
    assert len(result["copied"]) == 4
    assert all(tag not in historical[p] for p, _, tag in stores.writes if tag)
    assert (
        promote_checkout(layout.path, proof, ids, stores, catalog, append=True)[
            "copied"
        ]
        == []
    )
