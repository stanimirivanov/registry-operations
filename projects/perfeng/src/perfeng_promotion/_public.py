"""Copy only the disclosure-approved graph; recover by inspecting both destinations."""

import json
import subprocess

from ._checkout import LocalLayout, preview_checkout
from ._promotion import MANIFEST, Oras, address, digest, require

APPROVED_PROOF_MANIFEST = (
    "sha256:63ae47b3bbace37a8214085bb4121cea013d6cde1bb8d63e3669f7634d29f759"
)


def validate_versions(rows, allowed):
    """Include untagged active versions. A missing approved tag can be resumed."""
    versions = {}
    for row in rows:
        value = address(row["name"])
        require(value in allowed, "unexpected version in checkout package")
        require(value not in versions, "duplicate checkout package version")
        tags = row["metadata"]["container"]["tags"]
        require(
            isinstance(tags, list) and tags in ([], [allowed[value]]), "unexpected tag"
        )
        versions[value] = tags
    return versions


class PublicStore(Oras):
    manifest_options = ("--distribution-spec", "v1.1-referrers-api")

    def push(self, package, item, data, tag=None):
        target = self.endpoint(package)
        if tag is None:
            kind = "blob"
            args = [
                "--size",
                str(len(data)),
                target + "@" + item["digest"],
            ]
        else:
            kind = "manifest"
            args = [
                *self.manifest_options,
                "--media-type",
                MANIFEST,
                target + ":" + tag,
            ]
        subprocess.run(
            ["oras", kind, "push", *self.options, *args, "-"],
            input=data,
            check=True,
            stdout=subprocess.DEVNULL,
            timeout=90,
        )


def inputs(layout, bundle):
    preview = preview_checkout(layout, bundle)
    require(
        preview["roots"]["provenance"] == APPROVED_PROOF_MANIFEST,
        "changed proof manifest",
    )
    proof = preview["proofManifest"]
    generated = {
        preview["roots"]["provenance"]: (json.dumps(proof, indent=2) + "\n").encode(),
        proof["config"]["digest"]: b"{}",
        proof["layers"][0]["digest"]: bundle,
    }
    objects = {}
    packages = {}
    for package, members in preview["packages"].items():
        roots = {}
        for item in members:
            value = item["digest"]
            kind = "manifest" if item["mediaType"] == MANIFEST else "blob"
            if value not in objects:
                data = generated.get(value)
                if data is None:
                    data = LocalLayout().read(
                        str(layout.resolve()), kind, value, item["size"]
                    )
                require(
                    len(data) == item["size"] and digest(data) == value,
                    "wrong source bytes",
                )
                objects[value] = data
            if kind == "manifest":
                role = next(
                    role for role, root in preview["roots"].items() if root == value
                )
                roots[value] = (
                    preview["roots"]["installer"].replace(":", "-") + "-" + role
                )
        packages[package] = ({item["digest"]: item for item in members}, roots)
    return packages, objects


def inspect(store, catalog, package, expected_id, roots):
    info, rows = catalog(package)
    if info is None:
        require(expected_id == "absent", "reviewed package missing or inaccessible")
        return None, {}
    require(
        str(info["id"]) == expected_id, "package identity changed; review its grants"
    )
    require(info["visibility"] in {"private", "public"}, "unknown package visibility")
    versions = validate_versions(rows, roots)
    tags = {tag for assigned in versions.values() for tag in assigned}
    require(tags == store.tags(package), "registry and package tag inventory disagree")
    for value, assigned in versions.items():
        if assigned:
            require(store.resolve(package, assigned[0]) == value, "tag digest changed")
    return info, versions


def verify_members(store, package, members):
    for item in members:
        kind = "manifest" if item["mediaType"] == MANIFEST else "blob"
        raw = store.read(package, kind, item["digest"], item["size"])
        require(len(raw) == item["size"], "destination size mismatch")


def completed(versions, roots):
    return versions == {value: [tag] for value, tag in roots.items()}


def promote_checkout(layout, bundle, ids, store, catalog, *, verify_only=False):
    """Inventory both packages before writing; recheck every version and byte at exit."""
    packages, objects = inputs(layout, bundle)
    require(set(ids) == set(packages), "wrong destination selection")

    def snapshot(package):
        members, roots = packages[package]
        info, versions = inspect(store, catalog, package, ids[package], roots)
        if verify_only or (info and info["visibility"] == "public"):
            require(
                completed(versions, roots),
                "incomplete public or verification-only package",
            )
        # Existing manifests are evidence for resumption only after byte readback.
        for value in versions:
            manifest = json.loads(objects[value])
            verify_members(
                store,
                package,
                [
                    members[value],
                    manifest["config"],
                    *manifest["layers"],
                ],
            )
        return info, versions

    missing = {package for package in packages if snapshot(package)[0] is None}
    if verify_only:
        return {
            "status": "verified",
            "copied": [],
            "packages": {p: len(m) for p, (m, _) in packages.items()},
        }
    created = {}
    copied = []
    for package, (members, roots) in packages.items():
        if missing and package not in missing:
            continue
        info, versions = snapshot(package)
        for value, tag in roots.items():
            if versions.get(value) == [tag]:
                continue
            root = members[value]
            manifest = json.loads(objects[value])
            for item in [manifest["config"], *manifest["layers"]]:
                store.push(package, item, objects[item["digest"]])
            store.push(package, root, objects[value], tag)
            copied.append(value)
            if info is None:
                # Bootstrap creates a package. Its new ID and effective grants
                # must be inspected by the owner before any additional dispatch.
                new, rows = catalog(package)
                require(
                    new and new["visibility"] == "private",
                    "check new package visibility and grants",
                )
                require(
                    validate_versions(rows, roots) == {value: [tag]}
                    and store.tags(package) == {tag}
                    and store.resolve(package, tag) == value,
                    "unexpected bootstrap inventory",
                )
                verify_members(
                    store, package, [root, manifest["config"], *manifest["layers"]]
                )
                created[package] = new["id"]
                break
    if created:
        return {
            "status": "review-new-packages",
            "packageIds": created,
            "copied": copied,
        }
    for package, (members, roots) in packages.items():
        _, versions = inspect(store, catalog, package, ids[package], roots)
        require(completed(versions, roots), "incomplete destination version inventory")
        verify_members(store, package, members.values())
    return {
        "status": "verified",
        "copied": copied,
        "packages": {p: len(m) for p, (m, _) in packages.items()},
    }
