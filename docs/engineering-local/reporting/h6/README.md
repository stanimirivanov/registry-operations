# H7 reporting · Registry Operations

The [workflow](../../../../.github/workflows/h7-reporting.yml) runs only on pushes to
`feature/h7-reporting` with read access to repository contents. It does not
replace a required check or authorize a deployment, release or promotion.
Stop pushing to that branch to stop collecting evidence.

The [H6 record](record.json) and [results](results.md) are historical expectations.
Their source revision and earlier evidence hashes describe that trial only.
The H7 test checks the actual clean checkout, prints its commit and tree, verifies
the locked files and runs the observer again. A successful report requires
pass, fail, blocked and restored pass in that order. The missing case exits zero.
Comparing just exit codes loses this distinction.

The synthetic retry ledger uses a Go overlay only in the observer process.
The controls inject an extra attempt, omit the history check and restore
the original. Keep both manual routes frozen.

The installed verifier requires the [reviewed names](../../../../internal/verify/required.go)
and all eight package results. Only the package without tests can report a
package skip. The [command test](../../../../internal/verify/testdata/evidence_test.go)
consumes both real streams. It removes each terminal event, injects each
named skip and checks diagnostics, duplicate rejection and restoration.
The independent inventory and Cosign checks still run separately. If the
suite changes, review the actual additions and removals against both
inventories before updating either one.

The verifier reads one Go JSON event per line within the Go scanner limit.
It rejects duplicate or ambiguous fields and reports known failures before
gaps, regardless of event order. H7 checks each suite against the [reviewed
275 tests and eight package results](https://github.com/stanimirivanov/registry-operations/actions/runs/52797498475/job/163426274693).
It compares the SHA-256 of sorted `package test action` lines with a final
newline and an empty test field for packages. Normal and race captures must
be distinct. The supplement must report the package, TestInventory,
TestProof and all five proof children, including signature and restoration.

If a profile command fails, the workflow keeps the failure and reports
named failures, skips and unavailable captures without printing raw output.
After a correction rerun the complete job on the new commit.

## Replay

Use a fresh Linux amd64 checkout of the exact push SHA, Go 1.27.3 with cgo
and an empty absolute `RUNNER_TEMP` outside the checkout. Use the job's Go
environment and set `H7_SHA` to that expected full SHA. Prepare the public
inputs as shown in the workflow. Install the locked ORAS binary on PATH and
use a disposable loopback registry at the job image digest. Export its
assigned port as PERFENG_TEST_REGISTRY_PORT and stop it after the run.
Run the final shell step verbatim with `GOPROXY=off GONOPROXY=none`.
For a focused check after its environment exports, run

```sh
go test -tags=h7 -count=1 -timeout 15m -v -run '^Test(Live|IncompleteEvidence)$' ./docs/engineering-local/reporting/h6/testdata
```

Require a complete job and the same SHA, tree, workflow, Go tool, prepared
inputs and claim in both places. Compare all lines beginning with `H7 `
after removing runner timestamps and sorting in C locale. Retain duplicates.
Check binary digests separately. Missing results or a different checkout
prevent a parity decision. Raw event streams stay in temporary storage.
