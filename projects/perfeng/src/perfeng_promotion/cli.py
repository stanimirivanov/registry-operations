"""Promote the enrolled synthetic release by digest, then read every object back."""

import argparse
import json
import sys
import os
from importlib.resources import files

from pathlib import Path

from ._checkout import preview_checkout
from ._promotion import (
    LIMIT,
    BASE,
    OWNER,
    RETAINED,
    Oras,
    checked_json,
    cosign,
    promote,
    require,
    run,
)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--preview-checkout",
        type=Path,
        metavar="LAYOUT",
        help="preview the authorized checkout offline; read the verified proof bundle from stdin",
    )
    parser.add_argument("descriptor", nargs="?")
    parser.add_argument("provenance", nargs="?")
    args = parser.parse_args()
    if args.preview_checkout is not None:
        if args.descriptor is not None or args.provenance is not None:
            parser.error("checkout preview takes no digest overrides")
        try:
            preview = preview_checkout(
                args.preview_checkout, sys.stdin.buffer.read(LIMIT + 1)
            )
        except ValueError as exc:
            parser.exit(1, f"checkout preview refused: {exc}\n")
        print(json.dumps(preview, indent=2))
        return
    if args.descriptor is None or args.provenance is None:
        parser.error("private fixture promotion requires descriptor and provenance")
    fixture = checked_json(
        files("perfeng_promotion").joinpath("fixture.json").read_bytes()
    )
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
