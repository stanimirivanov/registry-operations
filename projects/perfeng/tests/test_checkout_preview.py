"""Public checkout preview through the Operations entry point."""

import json
import subprocess
import sys

import pytest
from test_promotion import BUNDLE, EMPTY, MANIFEST, Layout, descriptor, digest

from perfeng_promotion import _checkout


def test_preview_refuses_unapproved_bundle_before_registry_access(tmp_path):
    result = subprocess.run(
        [
            sys.executable,
            "-m",
            "perfeng_promotion",
            "--preview-checkout",
            str(tmp_path),
        ],
        check=False,
        input=b"unreviewed bundle",
        capture_output=True,
    )
    assert result.returncode != 0
    assert b"proof bundle differs from the Operations receipt" in result.stderr
    assert not result.stdout


def test_cli_refuses_digest_overrides(tmp_path):
    result = subprocess.run(
        [
            sys.executable,
            "-m",
            "perfeng_promotion",
            "--preview-checkout",
            str(tmp_path),
            "another-digest",
        ],
        check=False,
        input=b"",
        capture_output=True,
    )
    assert result.returncode == 2
    assert b"no digest overrides" in result.stderr
    assert not result.stdout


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
    return layout, roots, proof


def test_preview_inventory_matches_producer_encoding(checkout):
    layout, roots, proof = checkout
    unrelated = layout.manifest(
        layout.blob(EMPTY, b"{}"), [layout.blob("text/plain", b"outside disclosure")]
    )
    result = _checkout.preview_checkout(layout.path, proof)
    assert result == _checkout.preview_checkout(layout.path, proof)
    argo, releases = result["packages"].values()
    assert set(result["packages"]) == {
        "ghcr.io/stanimirivanov/perfeng-deploy/argo",
        "ghcr.io/stanimirivanov/perfeng-deploy/releases",
    }
    assert (len(argo), len(releases)) == (5, 6)
    for role in ("installer", "enrollment", "workload"):
        members = releases if role == "installer" else argo
        assert roots[role] in members
        raw = (layout.path / "blobs/sha256" / roots[role]["digest"][7:]).read_bytes()
        manifest = json.loads(raw)
        assert all(
            child in members for child in [manifest["config"], *manifest["layers"]]
        )
    assert unrelated["digest"] not in json.dumps(result)
    assert proof.decode() not in json.dumps(result)
    # Independent producer convention from Deploy's stage-candidate action.
    expected = subprocess.check_output(
        [
            "jq",
            "-n",
            "--arg",
            "m",
            MANIFEST,
            "--arg",
            "t",
            BUNDLE,
            "--argjson",
            "c",
            json.dumps(descriptor(EMPTY, b"{}")),
            "--argjson",
            "l",
            json.dumps(descriptor(BUNDLE, proof)),
            "--argjson",
            "s",
            json.dumps(roots["installer"]),
            "{schemaVersion:2,mediaType:$m,artifactType:$t,config:($c|{mediaType,digest,size}),layers:[($l|{mediaType,digest,size})],subject:($s|{mediaType,digest,size})}",
        ]
    )
    assert result["proofManifest"] == json.loads(expected)
    assert result["roots"]["provenance"] == digest(expected)
    assert descriptor(MANIFEST, expected) in releases


@pytest.mark.parametrize(
    "role,child",
    [("installer", "config"), ("enrollment", "layers"), ("workload", "layers")],
)
def test_changed_or_missing_member_refused(checkout, role, child):
    layout, roots, proof = checkout
    blobs = layout.path / "blobs/sha256"
    root = json.loads((blobs / roots[role]["digest"][7:]).read_bytes())
    node = root["layers"][0] if child == "layers" else root["config"]
    path = blobs / node["digest"][7:]
    if role == "enrollment":
        path.unlink()
    else:
        path.write_bytes(b"x" * node["size"])
    with pytest.raises(ValueError):
        _checkout.preview_checkout(layout.path, proof)
