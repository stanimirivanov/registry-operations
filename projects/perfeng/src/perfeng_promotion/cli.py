"""Promote the enrolled synthetic release by digest, then read every object back."""

import argparse
import os
from importlib.resources import files

from ._promotion import (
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
    parser.add_argument("descriptor")
    parser.add_argument("provenance")
    args = parser.parse_args()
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
