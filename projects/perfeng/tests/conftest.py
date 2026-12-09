"""Shared synthetic checkout for promotion tests."""

import json

import pytest
from test_promotion import EMPTY, Layout, digest

from perfeng_promotion import _checkout, _public


@pytest.fixture
def checkout(tmp_path, monkeypatch):
    layout = Layout(tmp_path / "layout")
    config = layout.blob(EMPTY, b"{}")
    roots = {}
    for role in ("enrollment", "workload"):
        roots[role] = layout.manifest(
            config,
            [layout.blob("application/vnd.oci.image.layer.v1.tar+gzip", role.encode())],
        )
    argo = "ghcr.io/stanimirivanov/perfeng-deploy/argo"
    selection = {role: argo + "@" + item["digest"] for role, item in roots.items()}
    roots["installer"] = layout.manifest(
        layout.blob("application/json", json.dumps(selection).encode()),
        [layout.blob("application/octet-stream", b"installer")],
    )
    proof = b"synthetic recovered bundle"
    monkeypatch.setattr(_checkout, "INSTALLER", roots["installer"]["digest"])
    monkeypatch.setattr(_checkout, "PROOF", digest(proof))
    preview = _checkout.preview_checkout(layout.path, proof)
    monkeypatch.setattr(
        _public, "APPROVED_PROOF_MANIFEST", preview["roots"]["provenance"]
    )
    return layout, roots, proof
