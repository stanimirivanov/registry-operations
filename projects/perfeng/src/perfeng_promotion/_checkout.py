"""Plan the one authorized checkout graph from local content addresses."""

import base64
import json
import subprocess
from pathlib import Path

from ._promotion import (
    BUNDLE,
    EMPTY,
    MANIFEST,
    Oras,
    checked_json,
    descriptor,
    digest,
    release_member,
    require,
)

# Operations disclosure and custody decisions in perfeng-deploy#68.
PACKAGE = "ghcr.io/stanimirivanov/perfeng-deploy"
INSTALLER = "sha256:ebf9d514baea58e4ff5f0d28ca627d3bedebc07a06bf9a751f78e6912ac4a518"
PROOF = "sha256:a07a17887b223f55ee3ba72cb8164bccaa64ed56c4338c19d3462843cee3d91e"


class LocalLayout(Oras):
    """Use only the OCI layout transport for manifest and blob reads."""

    options = ("--oci-layout",)


def _members(store, layout, selected):
    raw, config = release_member(store, layout, selected)
    manifest = checked_json(raw)
    root = descriptor(MANIFEST, raw)
    return root, checked_json(config), [root, manifest["config"], *manifest["layers"]]


def enroll_proof(bundle):
    """Send only the receipt-bound bundle to the fixed Operations Environment."""
    verify_bundle(bundle)
    subprocess.run(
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
        input=base64.b64encode(bundle),
        check=True,
        timeout=60,
    )


def verify_bundle(bundle):
    require(digest(bundle) == PROOF, "proof bundle differs from the Operations receipt")


def preview_checkout(layout: Path, bundle: bytes, *, selection=None):
    """Return package inventories and the proof manifest without registry access."""
    installer_digest, bundle_digest = selection or (INSTALLER, PROOF)
    require(
        digest(bundle) == bundle_digest,
        "proof bundle differs from the Operations receipt",
    )
    require(layout.is_dir(), "expected a local OCI layout directory")
    source = str(layout.resolve())
    store = LocalLayout()
    installer, config, release_objects = _members(store, source, installer_digest)
    argo_package = PACKAGE + "/argo"
    argo_objects = {}
    roots = {"installer": installer_digest}
    for role in ("enrollment", "workload"):
        package, selected = config[role].split("@")
        require(package == argo_package, "unexpected checkout Argo package")
        _, _, members = _members(store, source, selected)
        roots[role] = selected
        argo_objects.update((item["digest"], item) for item in members)

    # Match the order, indentation and trailing LF of Deploy's jq proof manifest.
    proof_config = descriptor(EMPTY, b"{}")
    proof_layer = descriptor(BUNDLE, bundle)
    manifest = {
        "schemaVersion": 2,
        "mediaType": MANIFEST,
        "artifactType": BUNDLE,
        "config": proof_config,
        "layers": [proof_layer],
        "subject": installer,
    }
    proof = descriptor(MANIFEST, (json.dumps(manifest, indent=2) + "\n").encode())
    roots["provenance"] = proof["digest"]
    return {
        "roots": roots,
        "packages": {
            argo_package: list(argo_objects.values()),
            PACKAGE + "/releases": [*release_objects, proof_config, proof_layer, proof],
        },
        "proofManifest": manifest,
    }
