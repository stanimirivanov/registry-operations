# Recovering a private Perfeng result offline

[The example](testdata/complete.json) gives the [Operations verifier](https://github.com/stanimirivanov/registry-operations/issues/33)
and [Perfeng acquisition owner](https://github.com/stanimirivanov/perfeng-deploy/issues/318)
an internal v1 test case. It adds no CLI or registry access.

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
