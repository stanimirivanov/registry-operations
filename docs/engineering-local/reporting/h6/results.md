# H6 · Retry history and synthetic write attempts

stanimirivanov/registry-operations · Registry Operations owner · Development · offline reporting

Tested `ee6ca938caa52ebd969e85bc8703c070c8c59a26` against [this inventory](record.json). [Replay and profile limits](README.md).

Preserve original run 71 attempt 2, keep unknown history unknown, attempt each role once and perform no additional write on completed replay.

| Scenario | Exit | package | TestPreserveOriginalAcrossRetry | TestUnknownOriginal | TestH5Attempts | Verdict |
|---|---|---|---|---|---|---|
| complete | 0 | pass | pass | pass | pass | **pass** |
| fault | 1 | fail | pass | pass | fail | **fail** |
| unavailable | 0 | pass | absent | pass | pass | **blocked** |
| restored | 0 | pass | pass | pass | pass | **pass** |

The attempt ledger caught a second synthetic workload entry after acknowledgement loss. Filtering out TestPreserveOriginalAcrossRetry left both other tests and the package green.

**Retry.** Remove the injection and filter. Require both history completions and the original five-entry ledger.

**Still open.** H5 found that the installed verifier accepted missing history. This offline hook gives no live no-send assurance. Both manual routes remain disabled.
