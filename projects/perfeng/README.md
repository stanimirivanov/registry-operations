# Perfeng enrollment

Perfeng is the first enrolled project for registry qualification. This record defines the agreed access model. Actual grants and qualification results are tracked in [Infrastructure #226](https://github.com/stanimirivanov/k8s-infrastructure/issues/226).

| Responsibility | Owner |
| --- | --- |
| Build candidates, publish candidate manifests, maintain the installer and its read-only acquisition workflow | stanimirivanov/perfeng-deploy |
| Verify candidate inputs, promote to retained packages and report the final digest references | Operations through stanimirivanov/registry-operations |
| Approve a release after verifying the independent recovery copy | Operations through the separate private approval repository |
| Qualify registry access, isolation, retention and restore | stanimirivanov/k8s-infrastructure |

## Qualification packages

All paths below are under `ghcr.io/stanimirivanov/`. The intended visibility is private.

| Scope | Argo package | Release and provenance package |
| --- | --- | --- |
| Perfeng candidates (tenant A) | `registry-qualification-a/argo` | `registry-qualification-a/releases` |
| Perfeng retained (tenant A) | `registry-qualification-a-retained/argo` | `registry-qualification-a-retained/releases` |
| Tenant B isolation controls | `registry-qualification-b/argo` | `registry-qualification-b/releases` |

## Agreed effective grants

| Principal | A candidate Argo | A candidate releases | A retained Argo | A retained releases | Both B packages |
| --- | --- | --- | --- | --- | --- |
| perfeng-deploy candidate publisher | Write | Write | Read | Read | Deny |
| registry-operations promotion job | Read | Read | Write | Write | Deny |
| perfeng-deploy installer acquisition job | Read | Read | Read | Read | Deny |
| Argo repo-server machine account | Deny | Deny | Read | Deny | Deny |
| k8s-infrastructure tenant B publisher | Deny | Deny | Deny | Deny | Write |
| Anonymous | Deny | Deny | Deny | Deny | Deny |

Write includes pull. The two Deploy jobs share repository-level grants; the acquisition job restricts its token to package reads. For approved installations its allowlist must select the retained pair. The approved descriptor must bind the final retained destinations. Only Operations has workflow write access to Perfeng retained packages. Tenant B has no enrollment here; its packages exist in this matrix solely to test isolation.

Use explicit package grants and check their effective roles after bootstrap. The first retention test pairs a successful candidate write with three independent attempts by the ordinary publisher on each retained package: new tag creation, tag replacement and version deletion. Verify each denial and original content through an independent reader. Production publication stays gated on Infrastructure qualification.

## Promote the private qualification fixture

Run the protected `qualify-candidate.yml` workflow in Perfeng Deploy. It publishes the reviewed ConfigMap-only graph to the candidate pair with the final retained package names already embedded in its Argo Applications and signed descriptor. Record the installer manifest digest (D) and the Cosign proof manifest digest (P) from that run. Operations enrolls this one D and its expected signed statement in [fixture.json](src/perfeng_promotion/fixture.json). A change to the fixture requires review of that file, the generated manifests and the producer.

Dispatch **Promote synthetic Perfeng release** on protected `main` in this repository. Supply D as `descriptor` and P as `provenance`. The promotion job checks private visibility on all four packages, reads the candidate graphs by digest, checks the exact SLSA statement and verifies the builder's GitHub Actions identity and transparency evidence with Cosign. The retained Argo and release packages must already exist and grant this repository Write. Both candidate packages must grant Read.

The run summary lists four retained digest references after all destination manifests, configs and layers pass readback. A failed run can leave a subset of the four tags. Retry with the **same D and P**. Promotion reuses matching tags and stops on a conflicting tag. Investigate the existing version under Operations custody before choosing another action. A new producer signature for the same D can yield a different P.

Give the installer the retained installer and proof references. Operations approval requires its own independent recovery copy and signed decision. This qualification route has no production release selector, private signing key or installer authority.

To reproduce the copy and fault-injection tests offline, put checksum-verified ORAS 1.3.0 on PATH and from `projects/perfeng` run `uv sync --locked --no-editable` and `.venv/bin/pytest -q`. Set `PERFENG_QUALIFICATION_LAYOUT` to a freshly generated Perfeng qualification OCI layout to run the same tests against the enrolled D. The offline tests substitute the signer-verification result; the protected run exercises the actual keyless identity.

For the matched DELETE control, use the private bootstrap visibility package and its single designated version `1722345915`. Give the Deploy repository temporary Read there and confirm Operations has Admin. Run the Deploy matched-control workflow first with production publication gated. Inspect its before/after GETs and DELETE request ID, then supply that successful run ID to **Matched Perfeng DELETE control** on protected Operations main. Record both summaries in Infrastructure #226 and remove the temporary Deploy grant. A publisher success here means the experiment captured a refusal and subsequent readback. The retention qualification criterion is decided separately.

### Qualify digest selection after a tag moves

For Infrastructure #226, dispatch **Qualify retained Perfeng Argo alias** on protected Operations main with phase `seed`. Wait for the independent readback of `registry-qualification-a-retained/argo:qualification-discovery` at the workload digest. Compare the digest-pinned Application’s manifests with the reviewed ConfigMap fixture. Then dispatch `move` and retain the independent readback at the enrollment digest. Force a cold repo-server comparison with the Application still pinned to the original workload digest. Record both run URLs and both manifest comparisons in #226.

Each phase accepts a retry at its own destination. A move requires an existing alias, and a seed refuses to reset a moved alias. On any unexpected digest or failed readback, stop and inspect the current mapping. This qualification uses the private synthetic Argo package only.

## Preview the authorized public checkout

Operations owns the public destinations `ghcr.io/stanimirivanov/perfeng-deploy/argo` and
`ghcr.io/stanimirivanov/perfeng-deploy/releases`. The [disclosure authorization](https://github.com/stanimirivanov/perfeng-deploy/issues/68#issuecomment-7558939754)
covers one installer descriptor, its two transitively pinned Argo roots and the
existing proof verified in [Operations custody](https://github.com/stanimirivanov/perfeng-deploy/issues/68#issuecomment-7558635011).

From this project directory, use the installed locked promotion package, the pinned
ORAS 1.3.0 and age tools, and the same reviewed OCI layout used for signing.
Set `LAYOUT` to that directory, `BUNDLE_AGE` to the retained ciphertext, and
`AGE_IDENTITY` to the enrolled identity file. Run in an offline shell.

```bash
set -o pipefail
age --decrypt --identity "$AGE_IDENTITY" "$BUNDLE_AGE" |
  .venv/bin/python -I -m perfeng_promotion --preview-checkout "$LAYOUT"
```

The preview checks the proof's exact byte hash against the verified receipt,
reads the authorized manifests and verifies their config and layer bytes.
It prints the per-package object inventory and the proof manifest. For the
reviewed input the proof manifest digest is
`sha256:63ae47b3bbace37a8214085bb4121cea013d6cde1bb8d63e3669f7634d29f759`.
Its subject is the installer descriptor. Its layer is the signed bundle in
custody. The preview consumes the bundle through stdin and emits metadata only.

Before a future public promotion, Operations must verify its exclusive write
authority and inventory every existing version in each destination. Stop on
any unrelated version, unexpected grant, changed digest or destination.
Public visibility applies to the whole package and is permanent. After the
reviewed bytes are promoted, verify anonymous digest-pinned installer and Argo
reads under Deploy #68. Installation and production enablement require their
own decisions.

### Promote the authorized checkout

Use **Promote the authorized Perfeng checkout** from protected Operations `main`.
The only dispatch inputs are the identities of the two destination packages. The
workflow rebuilds the authorized Deploy revision and uses the signed proof from
custody. It never signs another statement. Installation approval is separate.

1. In GitHub, configure the Operations Environment `perfeng-public-promotion` for
   protected `main` only. From the checkout and custody shell used for the preview,
   enroll the receipt-bound bundle once. Only the approved bundle goes to this
   Environment. The age key stays on the laptop.

   ```bash
   set -o pipefail
   age --decrypt --identity "$AGE_IDENTITY" "$BUNDLE_AGE" |
     .venv/bin/python -I -m perfeng_promotion --enroll-checkout-proof
   ```

2. As the namespace owner, confirm both package names in the owner's complete
   package inventory. An authenticated owner session with `read:packages` can
   run the following. Confirm the login and successful completion of all pages
   and verify both rows report private visibility. If either is missing or public,
   stop here. Package provisioning is a separate Operations task.

   ```bash
   gh api user --jq .login
   gh api --paginate '/user/packages?package_type=container&per_page=100' \
     --jq '.[] | select(.name == "perfeng-deploy/argo" or .name == "perfeng-deploy/releases") | [.name,.id,.visibility] | @tsv'
   ```

   For each existing package, inspect **Manage access**, inherited source
   repository access, and **Manage Actions access** in Package settings. Check
   effective collaborators and writers on any inherited repository. Only the
   Operations owner and protected Operations publisher may write or administer
   the package. Stop on unknown grants, incomplete visibility, or concurrent
   administrative changes. Keep this exclusive-writer window through the last
   visibility change. The workflow token cannot audit the owner's grants.

3. The Operations owner dispatches on protected `main` with the reviewed
   numeric IDs as `argo_id` and `releases_id`. The writer checks both names,
   IDs, private visibility and version inventories before its first upload.
   A missing, inaccessible, public or replaced destination stops staging.
   If a run is interrupted, review both current packages before retrying.

4. Private staging accepts at most one provisioning version in each package.
   Its sole tag must be `provisioning-marker` and its manifest digest must be
   `sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b`.
   Use the exact manifest bytes from the [qualified marker](https://github.com/stanimirivanov/perfeng-deploy/issues/68#issuecomment-7563221815)
   when provisioning. Rebuilding with a new creation timestamp changes its digest.

   A `retire-marker` summary means the writer has resolved all checkout tags
   and read back all five Argo and six release entries. Under the exclusive
   writer window, for each package listed in `retire`, match its current ID
   and private visibility to the reviewed destination. Use the summary values
   to recheck the two distinct tagged versions immediately before deletion:

   ```bash
   set -eu
   test "$(oras resolve "$PACKAGE:$CHECKOUT_TAG")" = "$CHECKOUT_DIGEST"
   test "$(oras resolve "$PACKAGE:provisioning-marker")" = "$MARKER_DIGEST"
   ```

   The package owner deletes only the marker version matching `markerDigest`.
   Keep the Actions grant at Write. If interrupted, rerun staging with the same
   IDs: it reports any remaining markers and reuses verified checkout versions.
   Stop on a changed identity, tag or digest.

5. Immediately before making **each** package public, recheck both packages'
   effective grants and run the read-only verification below from the custody
   shell using the reviewed IDs. Use an owner-authenticated `gh` session and
   ORAS with read access to both packages. Confirm `status: verified`, counts
   five and six and an empty `copied` list. GitHub's visibility change is
   package-wide and permanent. In the reviewed package's Settings, use
   **Change visibility**. Repeat verification before changing the other package.
   A timeout or API disagreement requires a new readback. Record the dispatch,
   IDs and readbacks in Deploy #68. Anonymous installer and Argo qualification
   follows under that issue.

   ```bash
   age --decrypt --identity "$AGE_IDENTITY" "$BUNDLE_AGE" |
     .venv/bin/python -I -m perfeng_promotion --verify-checkout "$LAYOUT" \
       --argo-id "$ARGO_ID" --releases-id "$RELEASES_ID"
   ```

The offline tests use isolated OCI layouts, interrupt after the Argo write
has landed, resume from a fresh reader and verify a completed retry. To exercise
the same test with the enrolled release, set `PERFENG_PUBLIC_LAYOUT` and
`PERFENG_PUBLIC_PROOF` to its layout and recovered proof in private ephemeral
storage. CI also runs the ORAS registry transport against a digest-pinned
loopback Distribution service with synthetic bytes. These rehearsals model
GHCR package metadata. Only a live owner review can establish effective grants.


## Append the reviewed SeaweedFS 4.58 release to the public pair

For Deploy #170 the protected checkout workflow rebuilds Deploy commit
`148801c5bf772055d052eed92fd6dcdad2d671cf` and uses the verified
proof from signing run 50076215763 in the dedicated Environment secret
`PERFENG_CHECKOUT_50076215763_PROOF_B64`. Supply Argo ID 17786824 and releases
ID 17786830. The append route checks both public package inventories and
all three prior releases’ checkout tags before writing. Retry the same selection after an
interruption. Compare anonymous installer acquisition and cold Argo rendering
on the enrolled disposable target before workload activation.
