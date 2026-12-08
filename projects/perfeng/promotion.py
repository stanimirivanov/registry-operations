"""Promote the enrolled synthetic release by digest, then read every object back."""

import argparse
import base64
import hashlib
import json
import os
import re
import selectors
import subprocess
import tempfile
import time
from pathlib import Path

OWNER = "stanimirivanov"
BASE = f"ghcr.io/{OWNER}/registry-qualification-a"
RETAINED = BASE + "-retained"
BUILDER = f"https://github.com/{OWNER}/perfeng-deploy/.github/workflows/qualify-candidate.yml@refs/heads/main"
ISSUER = "https://token.actions.githubusercontent.com"
MANIFEST = "application/vnd.oci.image.manifest.v1+json"
EMPTY = "application/vnd.oci.empty.v1+json"
BUNDLE = "application/vnd.dev.sigstore.bundle.v0.3+json"
# All qualification manifests and layers fit inside this bound.
LIMIT = 4 << 20


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def address(value):
    require(
        isinstance(value, str) and re.fullmatch(r"sha256:[0-9a-f]{64}", value),
        "expected a lowercase SHA-256 digest",
    )
    return value


def descriptor(media, data):
    return {"mediaType": media, "size": len(data), "digest": digest(data)}


def checked_json(raw):
    def unique(pairs):
        result = dict(pairs)
        require(len(result) == len(pairs), "duplicate JSON key")
        return result

    return json.loads(raw, object_pairs_hook=unique)


def run(*args):
    return subprocess.check_output(args, timeout=90)


def bounded_read(args, limit, timeout):
    deadline = time.monotonic() + timeout
    raw = bytearray()
    with subprocess.Popen(args, stdout=subprocess.PIPE) as child:
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(child.stdout, selectors.EVENT_READ)
                while True:
                    remaining = deadline - time.monotonic()
                    if remaining <= 0 or not selector.select(remaining):
                        raise TimeoutError("OCI read timed out")
                    chunk = os.read(
                        child.stdout.fileno(), min(65536, limit + 1 - len(raw))
                    )
                    if not chunk:
                        break
                    raw.extend(chunk)
                    require(
                        len(raw) <= limit, "OCI object exceeds synthetic fixture budget"
                    )
            status = child.wait(timeout=max(0, deadline - time.monotonic()))
            require(status == 0, "could not read selected OCI object")
        except subprocess.TimeoutExpired as exc:
            raise TimeoutError("OCI read timed out") from exc
        finally:
            if child.poll() is None:
                child.kill()  # Popen's context manager reaps the process on exit.
    return bytes(raw)


class Oras:
    """Fixed package routing in Actions; tests map the same packages to local OCI stores."""

    read_timeout = 90
    options = ()
    copy_options = ()

    def endpoint(self, package):
        return package

    def read(self, package, kind, value, limit):
        args = ["oras", kind, "fetch", "--output", "-", *self.options]
        args.append(self.endpoint(package) + "@" + address(value))
        raw = bounded_read(args, limit, self.read_timeout)
        require(digest(raw) == value, "wrong OCI object bytes")
        return raw

    def tags(self, package):
        return set(
            run("oras", "repo", "tags", *self.options, self.endpoint(package))
            .decode()
            .splitlines()
        )

    def resolve(self, package, tag):
        return (
            run("oras", "resolve", *self.options, self.endpoint(package) + ":" + tag)
            .decode()
            .strip()
        )

    def copy(self, source, value, destination, tag):
        run(
            "oras",
            "cp",
            *self.copy_options,
            self.endpoint(source) + "@" + value,
            self.endpoint(destination) + ":" + tag,
        )


def blob(store, package, member):
    size = member["size"]
    require(type(size) is int and 0 <= size <= LIMIT, "invalid OCI child size")
    raw = store.read(package, "blob", member["digest"], size)
    require(len(raw) == size, "OCI child size mismatch")
    return raw


def release_member(store, package, value):
    raw = store.read(package, "manifest", value, LIMIT)
    manifest = checked_json(raw)
    config = blob(store, package, manifest["config"])
    (layer,) = manifest["layers"]
    blob(store, package, layer)
    return raw, config


def verify_proof(store, package, proof, installer, expected, verifier):
    raw = store.read(package, "manifest", proof, LIMIT)
    manifest = checked_json(raw)
    (layer,) = manifest["layers"]
    bundle = blob(store, package, layer)
    require(
        manifest
        == {
            "schemaVersion": 2,
            "mediaType": MANIFEST,
            "artifactType": BUNDLE,
            "subject": descriptor(MANIFEST, installer),
            "config": descriptor(EMPTY, b"{}"),
            "layers": [descriptor(BUNDLE, bundle)],
        },
        "proof does not bind the selected descriptor and bundle",
    )
    require(blob(store, package, manifest["config"]) == b"{}", "invalid proof config")
    envelope = checked_json(bundle)
    dsse = envelope["dsseEnvelope"]
    statement = checked_json(base64.b64decode(dsse["payload"], validate=True))
    require(
        dsse["payloadType"] == "application/vnd.in-toto+json" and statement == expected,
        "wrong signed subject, builder, or release materials",
    )
    verifier(installer, bundle)


def cosign(installer, bundle):
    envelope = checked_json(bundle)
    (entry,) = envelope["verificationMaterial"]["tlogEntries"]
    require(
        entry["inclusionProof"]["checkpoint"]["envelope"],
        "missing inclusion checkpoint",
    )
    with tempfile.TemporaryDirectory() as work:
        document, signature = Path(work) / "descriptor.json", Path(work) / "bundle.json"
        document.write_bytes(installer)
        signature.write_bytes(bundle)
        run(
            "cosign",
            "verify-blob-attestation",
            "--type",
            "slsaprovenance1",
            "--bundle",
            str(signature),
            "--certificate-identity",
            BUILDER,
            "--certificate-oidc-issuer",
            ISSUER,
            str(document),
        )


def graph(store, prefix, selected, proof, fixture, verifier):
    releases, argo = prefix + "/releases", prefix + "/argo"
    installer, raw_config = release_member(store, releases, selected)
    config = checked_json(raw_config)
    roles = []
    for role in ("workload", "enrollment"):
        package, value = config[role].split("@")
        require(
            package == RETAINED + "/argo",
            "descriptor must bind the retained Argo package",
        )
        release_member(store, argo, address(value))
        roles.append((role, "argo", value))
    verify_proof(store, releases, proof, installer, fixture["statement"], verifier)
    return [
        *roles,
        ("installer", "releases", selected),
        ("provenance", "releases", proof),
    ]


def promote(selected, proof, fixture, store, verifier):
    require(
        address(selected) == fixture["descriptor"],
        "select the reviewed synthetic descriptor",
    )
    address(proof)
    roles = graph(store, BASE, selected, proof, fixture, verifier)
    planned = []
    for role, name, value in roles:
        dst = RETAINED + "/" + name
        tag = selected.replace(":", "-") + "-" + role
        if tag in store.tags(dst):
            require(
                store.resolve(dst, tag) == value,
                "existing retained tag conflicts: " + role,
            )
        else:
            planned.append((BASE + "/" + name, value, dst, tag))
    for src, value, dst, tag in planned:
        store.copy(src, value, dst, tag)
    for role, name, value in roles:
        tag = selected.replace(":", "-") + "-" + role
        require(
            store.resolve(RETAINED + "/" + name, tag) == value,
            "retained tag readback failed",
        )
    graph(store, RETAINED, selected, proof, fixture, verifier)
    return {role: RETAINED + "/" + name + "@" + value for role, name, value in roles}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("descriptor")
    parser.add_argument("provenance")
    args = parser.parse_args()
    fixture = checked_json(Path(__file__).with_name("fixture.json").read_bytes())
    # All four packages must already exist and be private before the first copy.
    for prefix in (BASE, RETAINED):
        for name in ("argo", "releases"):
            package = prefix.rsplit("/", 1)[1] + "%2F" + name
            visibility = run(
                "gh",
                "api",
                f"/users/{OWNER}/packages/container/{package}",
                "--jq",
                ".visibility",
            ).strip()
            require(visibility == b"private", "qualification package is not private")
    result = promote(args.descriptor, args.provenance, fixture, Oras(), cosign)
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as out:
        for role, ref in result.items():
            print(f"- {role}: `{ref}`", file=out)


if __name__ == "__main__":
    main()
