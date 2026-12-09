"""Public promotion checks include GHCR versions with no tags."""

import pytest


def test_unrelated_untagged_version_blocks_copy():
    from perfeng_promotion._public import validate_versions

    with pytest.raises(ValueError, match="unexpected version"):
        validate_versions([{"name":"sha256:" + "f"*64, "metadata":{"container":{"tags":[]}}}], {"sha256:"+"a"*64:"approved"})
