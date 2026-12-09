"""Read the GHCR package identity and all active versions, including untagged ones."""

import re
import subprocess
from urllib.parse import quote

from ._checkout import PACKAGE
from ._promotion import OWNER, checked_json, require, run


def catalog(package):
    require(package in {PACKAGE + "/argo", PACKAGE + "/releases"}, "unenrolled package")
    name = package.removeprefix(f"ghcr.io/{OWNER}/")
    path = f"/users/{OWNER}/packages/container/{quote(name, safe='')}"
    response = subprocess.run(
        ["gh", "api", "--include", path], check=False, capture_output=True, timeout=60
    )
    # gh emits HTTP headers even for an authenticated package lookup returning 404.
    header, separator, body = response.stdout.replace(b"\r\n", b"\n").partition(b"\n\n")
    status = header.split(b"\n", 1)[0].split()
    require(
        separator and len(status) >= 2 and status[0].startswith(b"HTTP/"),
        "package metadata unavailable",
    )
    if status[1] == b"404" and response.returncode == 1:
        return None, []  # Only accepted alongside an independent owner absence check.
    require(
        response.returncode == 0 and status[1] == b"200",
        "package metadata lookup failed",
    )
    info = checked_json(body)
    require(
        info["owner"]["login"] == OWNER
        and info["name"] == name
        and info["package_type"] == "container"
        and type(info["id"]) is int
        and info["id"] > 0,
        "wrong package identity",
    )
    pages = checked_json(
        run(
            "gh",
            "api",
            "--paginate",
            "--slurp",
            path + "/versions?state=active&per_page=100",
        )
    )
    require(
        isinstance(pages, list)
        and pages
        and all(isinstance(page, list) for page in pages),
        "invalid version pages",
    )
    rows = [row for page in pages for row in page]
    require(
        type(info["version_count"]) is int and len(rows) == info["version_count"],
        "incomplete or changing package inventory",
    )
    return info, rows


def review_id(value):
    require(
        value == "absent" or re.fullmatch(r"[1-9][0-9]*", value),
        "expected reviewed package ID or absent",
    )
    return value
