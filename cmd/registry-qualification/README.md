# Replay registry qualification

Build with Go 1.27.3 from the module root. The command accepts one control
name and a canonical JSON array on standard input, with a 64 KiB limit.
The field order follows the [examples](testdata). Whitespace is optional.

```sh
go build -trimpath -o /tmp/registry-qualification ./cmd/registry-qualification
/tmp/registry-qualification alias < cmd/registry-qualification/testdata/alias.json
```

Each record represents a normalized observation from a protected main run.
Package names are relative to ghcr.io/stanimirivanov. The reader is an
independent read-only observation. A prior run means the original workflow
and named step both succeeded. These synthetic claims do not authenticate a
run or authorize any action. The command has no writer or network client.

| Control | Required observations |
| --- | --- |
| provision | Owner 9111727 on first attempts. Sole marker, write tag, linked Operations repository, then exact version disappearance, empty versions and tags. |
| bootstrap | Either the grant-test visibility package or both private retained packages. Match the exact fixture payload for one run and attempt. |
| alias | Seed from absence or workload. Move from workload or enrollment. Compare the independent manifest hash after every transition. |
| delete | Publisher denied on the exact marker with unchanged readback. Separate Admin positive control linked to that run with subsequent absence. |

For [Infrastructure #226](https://github.com/stanimirivanov/k8s-infrastructure/issues/226),
provider owners still need trusted run and step identities, actor and grant
evidence, package and version listings, independent payload and alias hashes,
matched request IDs, response statuses and post-action reads. Keep those
decisions outside promotion. Withdraw this checker if the recorded contracts
drift. Never replay a real administrative action to repair missing evidence.
