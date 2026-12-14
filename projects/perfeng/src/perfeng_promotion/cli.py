"""Promote the enrolled synthetic release or the authorized public checkout."""

import argparse
import json
import os
import sys
from importlib.resources import files
from pathlib import Path

from ._checkout import PACKAGE, enroll_proof, preview_checkout
from ._ghcr import catalog, review_id
from ._promotion import (
    BASE,
    LIMIT,
    OWNER,
    RETAINED,
    Oras,
    checked_json,
    cosign,
    promote,
    require,
    run,
)
from ._public import PublicStore, promote_checkout


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    public = parser.add_mutually_exclusive_group()
    public.add_argument(
        "--preview-checkout",
        type=Path,
        metavar="LAYOUT",
        help="preview the authorized checkout offline; read the verified proof bundle from stdin",
    )
    public.add_argument(
        "--enroll-checkout-proof",
        action="store_true",
        help="enroll the approved proof from stdin in the Operations Environment",
    )
    public.add_argument("--append-checkout", type=Path, metavar="LAYOUT")
    public.add_argument("--promote-checkout", type=Path, metavar="LAYOUT")
    public.add_argument("--verify-checkout", type=Path, metavar="LAYOUT")
    parser.add_argument("--argo-id", type=review_id)
    parser.add_argument("--releases-id", type=review_id)
    parser.add_argument("descriptor", nargs="?")
    parser.add_argument("provenance", nargs="?")
    args = parser.parse_args()
    if args.enroll_checkout_proof:
        if any((args.descriptor, args.provenance, args.argo_id, args.releases_id)):
            parser.error("proof enrollment takes no overrides")
        enroll_proof(sys.stdin.buffer.read(LIMIT + 1))
        return
    layout = args.promote_checkout or args.verify_checkout or args.append_checkout
    if layout is not None:
        if (
            args.descriptor
            or args.provenance
            or args.preview_checkout
            or not args.argo_id
            or not args.releases_id
        ):
            parser.error(
                "public checkout requires both reviewed package IDs and no release overrides"
            )
        result = promote_checkout(
            layout,
            sys.stdin.buffer.read(LIMIT + 1),
            {PACKAGE + "/argo": args.argo_id, PACKAGE + "/releases": args.releases_id},
            PublicStore(),
            catalog,
            verify_only=args.verify_checkout is not None,
            append=args.append_checkout is not None,
        )
        print(json.dumps(result, indent=2))
        return
    if args.argo_id or args.releases_id:
        parser.error("package IDs require a public checkout route")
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
