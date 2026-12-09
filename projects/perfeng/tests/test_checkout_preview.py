"""Public checkout preview through the Operations entry point."""

import subprocess
import sys


def test_preview_refuses_unapproved_bundle_before_registry_access(tmp_path):
    result = subprocess.run(
        [
            sys.executable,
            "-m",
            "perfeng_promotion",
            "--preview-checkout",
            str(tmp_path),
        ],
        input=b"unreviewed bundle",
        capture_output=True,
    )
    assert result.returncode != 0
    assert b"proof bundle differs from the Operations receipt" in result.stderr
    assert not result.stdout
