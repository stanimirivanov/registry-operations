# Recovering a private Perfeng result offline

[The example](testdata/complete.json) gives the [Operations verifier](https://github.com/stanimirivanov/registry-operations/issues/33)
and [Perfeng acquisition owner](https://github.com/stanimirivanov/perfeng-deploy/issues/318)
an internal v1 test case. The [installed rehearsal](#stage-the-frozen-private-workflow-offline) has no registry access.

## What the caller trusts

1. Start with the [private enrollment](../../projects/perfeng/README.md#promote-the-private-qualification-fixture).
   The offline profile fixes the base revision, publisher, builder, issuer,
   package routes and private visibility. It pins the SHA-256 of the entire
   [reviewed fixture](../../projects/perfeng/src/perfeng_promotion/fixture.json),
   including D and the expected signed statement. Package IDs 101, 102, 201
   and 202 are synthetic. Live identities and grants require independent evidence.
2. Supply `OfflinePerfeng` with an independently reviewed selection. P selects
   the proof manifest for D. A new signature may change P and therefore the
   request ID. W and E identify the two Argo roots. The inventory digest
   identifies the expected object list for all four roles. The example uses
   synthetic P, W, E, inventory, attempts and readback. The resolver does
   not verify OCI contents, producer signatures or current permissions.
3. Give `Request.Resolve` an independently trusted Ed25519 public key and an
   exact lookup. The key must come from outside the returned record and
   lookup provider. The [test](recovery_test.go) holds the synthetic public
   key and detached signatures. No private key is needed to replay them.
   The adapter must supply the complete set of matches, report uncertainty
   and bound its own reads. Only one authenticated result may match.
   Production custody, retention and detection of withheld history still
   need qualification.

## How to read the example

The request ID is `sha256:` plus the lowercase SHA-256 of the compact JSON
`request` object alone, using the field order and spelling shown. The v1
profile fixes the following routes. Source and retained references use
the same digest at different package names.

| Role | Source | Retained |
| --- | --- | --- |
| Installer D and provenance P | Candidate releases, ID 101 | Retained releases, ID 201 |
| Workload W and enrollment E | Candidate Argo, ID 102 | Retained Argo, ID 202 |

The detached signature covers the exact result bytes, including whitespace.
The offline reader accepts up to 64 KiB for the whole snapshot. V1 uses the
example's JSON field order, explicit fields and Go JSON string encoding.
Mappings may arrive in any order. The resolver checks each complete pair,
then returns all four in D, P, W, E order. A lookup error, invalid signature
or conflicting record leaves no usable result. Preserve custody and
investigate the same request without repeating any write.

Run 71 failed on its first attempt. Its second attempt reused W and copied
the other three roles. Run 72 reused all four. The completion still names
run 71, attempt 2. If only later readback survives, use `original: null`
and preserve any known history. Empty actor or time strings on an attempt
mean unknown. Readback requires its own identity, revision, time and evidence.

V1 accepts valid RFC 3339 calendar dates and 24-hour times in
`YYYY-MM-DDTHH:MM:SS` form, optionally followed by a period and one to
nine fractional digits. Seconds range from 00 to 59. A final uppercase
`Z` or signed offset with hours 00 through 23 and minutes 00 through 59
is required. For example, `2026-12-28T12:03:00.1+02:00` and
`2026-12-28T10:03:00.100000000Z` represent the same instant.
The reader preserves the supplied text and rejects excess precision.

Within each run, known starts must follow attempt number order, allowing
equal instants. Readback falls after or at its own start and no later than
subsequent starts in its run. Every known start through the original in
the original run must also be at or before readback, even if its own start
is missing. Run numbers alone imply no ordering across runs.

The receiver must independently check the expected mapping and retained
bytes. Only the retained D and P enter administrative acquisition. Check W
and E against the descriptor. [Independent approval](https://github.com/stanimirivanov/registry-operations/issues/13),
provider qualification and installation remain separate.

## Replay

Run the test from the module root with Go 1.27.3.

```sh
GOWORK=off GOPROXY=off GOTOOLCHAIN=local go test -count=1 ./internal/promotion
```

`TestRecoveryAfterClientLoss` starts two independent clients in empty
directories. The second also tries a signed substitution of the candidate
address for retained D, duplicate results and a different trust root.
The tests restore the valid example after each refusal.

## Replay a complete recorded graph

Use Go 1.27.3 on Linux amd64. Stage the SDK from the reviewed
[PR 46 merge](https://github.com/stanimirivanov/deployment-primitives/pull/46)
with `go mod download` against go.sum. The merge and reviewed head share tree
`15bedc6b0743cfda933481953902c6d7283bee78`. Stage the public Cosign 3.0.2
Linux amd64 file as in the verification job. Then run

```sh
export GOWORK=off GOPROXY=off GOTOOLCHAIN=local
PERFENG_TEST_COSIGN=/absolute/path/to/cosign go test -count=1 ./internal/promotion
```

The CI evidence reader requires the installed Cosign subtests. The verifier
checks the executable and independently enrolled root digests, then passes
unlinked snapshots of the root, exact P layer and D manifest to offline
Cosign. The SDK checks each three-member graph, the subject and authenticated
claims. Operations compares the whole statement to the pinned fixture,
including the subject name, and checks the signed source revision separately
from the Operations enrollment revision. The index test checks the second
platform independently. The four Perfeng roots must be individual manifests.

Supply Request.Resume with bounded immutable recordings only. Selection.Inventory
is the SHA-256 digest of compact JSON containing four arrays in D, P, W, E
order. Each array contains the manifest, config and layer digest strings
including their sha256 prefixes. Obtain the expected digest independently.
Each authority observation must cover the four named packages, visibility,
resolved sources and exact grants. Use an exclusively controlled private
directory with Linux flock, hard links and directory sync. No foreign writer
may change it. Each role file holds a request ID, policy digest, mapping and
three original byte strings. The policy binds the custody key, root digest
and proof window. Tags are scoped by D and role. Changing P requires a new
selection and conflicts with existing bindings. Preserve the old directory.

Replay uses an existing signed v1 readback with the inventory as its evidence.
Only after retained verification does it append that record. It creates no
new attestation or historical claim. On a lost reply, reopen the same store
and supply the same reviewed inputs. Completed records can be recovered
without supplying Completion again. Inspect any conflict without removing
history. A crash can leave an unused temporary file. The lock protects
cooperating offline clients only. Keep the original route frozen on failure.

The [prebuilt test data](testdata/installer) comes from
[Perfeng 0be9263](https://github.com/stanimirivanov/perfeng-deploy/tree/0be9263ab13102c128bb1aaac4d54332b1e12735/tests/fixtures/installer-provenance).
It uses a test-only request, public synthetic root and invalid-domain builder.
D is 8ff58be0 and the exact bundle SHA-256 is
`32f92ef598efd8653bc3cc96de2da9828ed814436b56d67e1c0a92ce858061dd`.
The private D 0e12d017, hosted builder, actual grants and current public trust
root remain unqualified. Perfeng #318 must independently enroll the private
retained routes, read all four roles without candidate fallback and reject
a changed role before acquisition. Keep #13 approval separate.

## Stage the frozen private workflow offline

Operations owns [the disabled job](../../.github/workflows/perfeng-promotion.yml)
and its existing writer. The job checks out Operations Go sources at the
event revision under the protected main guard. It has read-only repository
access and no package write grant. Keep both dispatch routes disabled.
No project build, project checkout, credentials or provider are needed.
The separate Deploy reader runs outside the Operations job.

Use Linux amd64, Go 1.27.3 and the reviewed module in go.sum. Build from
the Operations root. Use an exclusively controlled local filesystem with
stable ancestors, private directories (0700) and singly linked files (0600).
Supply the independent reader built from perfeng-deploy 7920107 as an
absolute path in READER. Run these commands in a disposable shell.

```sh
set -eu
export GOWORK=off GOPROXY=off GOTOOLCHAIN=local
go mod verify
work=$(mktemp -d)
go build -buildvcs=false -trimpath -o "$work/rehearse" ./cmd/rehearse-private
mkdir -m700 "$work/inputs" "$work/session"
install -m600 internal/promotion/testdata/access.json internal/promotion/testdata/readback.json "$work/inputs/"
cd "$work"
./rehearse stage "$PWD/inputs" "$PWD/session" > /dev/null
mv inputs/readback.json supplied.json
./rehearse recover "$PWD/inputs" "$PWD/session"
"$READER" "$PWD/session"
```

Expect synthetic request 557e28af, inventory 4d10143b, readback 71/1
and four checked roles. Original attempt unknown. Retain the five records
independently of stdout. Recovery supplies no completion and cannot append.
The installed test checks bytes, inodes and modification times across
recovery. Exercise it with `go test -count=1 ./cmd/rehearse-private`.

The embedded sample is the JSON Replay from session() at Operations
6e8b4c1 under TZ=Europe/Sofia. It records the original timestamp offsets.
The separately supplied readback is the canonical signed envelope from
that session. Its public test seed grants no trust. Both paths pin the
whole envelope. The verifier replays the exact synthetic D and proof pair.
It cannot verify another producer or substitute for the Cosign tests.
The access file records a hypothetical writer, enrollment revision,
package IDs, visibility, sources and effective grants. Each inspection
compares the exact bytes with the enrolled expectation before writing.
These public fixtures model independent custody only on a disposable disk.

On refusal discard partial stdout and preserve all evidence. Restore the
reviewed input files from the same revision. For interrupted staging with
no completion, repeat stage with the original input and same session.
For a lost summary use recover. Escalate competing history, missing
retained bytes, duplicate links or uncertain sync to Operations. Never
overwrite the destination. Repeat controls in a fresh directory. Recovery
proves visibility only. No power-loss durability claim. To withdraw this
rehearsal revert its commits with both freezes intact. Keep the existing
writer and the previous procedure at 6e8b4c1 under its original hold.

Before replacement Operations still needs a separately approved private
adapter, protected independent custody, current identity and grant checks,
trust root and hosted proof for D 0e12d017. Infrastructure owns provider
qualification in #226. Deploy must independently read that actual result
and prove recovery before a separate Operations #13 decision and transfer.
No installation, promotion, release or change to #315 approval follows.
