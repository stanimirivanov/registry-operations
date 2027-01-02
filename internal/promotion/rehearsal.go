package promotion

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"os"
)

//go:embed testdata/sample.json
var sampleBytes []byte

// Rehearse replays only the synthetic #318 recording. The external readback
// belongs to the stage step. Recovery must rely entirely on retained custody.
// Both directories must be private, independent and exclusively controlled.
func Rehearse(ctx context.Context, inputs, store *os.Root, recoverOnly bool) (Result, error) {
	var x Replay
	if hash(sampleBytes) != "sha256:bb40733c8006c8b4cfba48ed848c349a0de54609b10748d224ef5f0bb1584842" || json.Unmarshal(sampleBytes, &x) != nil {
		return Result{}, refused
	}
	e := offlineEnrollment()
	e.Fixture = hash(x.Fixture)
	o := x.Objects
	b := binding{e, Selection{hash(o[0].Manifest), hash(o[1].Manifest), hash(o[2].Manifest), hash(o[3].Manifest), inventory(o)}}
	r := Request{b, "sha256:557e28af276cdf7e6e7ad90d8563b393ff37b4c265438d3f9d81e7c960c93181", "cf701902739661e490c2efe1b491f17b0e0cd1a5"}
	encoded, err := json.Marshal(b)
	if err != nil || hash(encoded) != r.ID() || inputs == nil {
		return Result{}, refused
	}
	expected, err := json.Marshal(struct {
		Writer, Revision string
		Authority        Authority
	}{"stanimirivanov/registry-operations", e.Revision, r.Authority()})
	if err != nil {
		return Result{}, refused
	}
	inspect := func() (Authority, error) {
		raw, ok, err := readRecord(inputs, "access.json", len(expected))
		if err != nil || !ok || !bytes.Equal(raw, expected) {
			return Authority{}, refused
		}
		return r.Authority(), nil
	}
	key, err := hex.DecodeString("3b6a27bcceb6a42d62a3a8d02a6f0d73653215771de243a63ac048a18b59da29")
	if err != nil {
		return Result{}, refused
	}
	s := Offline{Replay: x, Store: store, Key: key, Inspect: inspect, completionDigest: "sha256:a75a555c7154cfdc42b41a0dfaa92c5ff736c7dc06cc20f0891228bb29b2634f"}
	if !recoverOnly {
		raw, ok, err := readRecord(inputs, "readback.json", 100<<10)
		if err != nil || !ok || hash(raw) != s.completionDigest || json.Unmarshal(raw, &s.Completion) != nil {
			return Result{}, refused
		}
	}
	// Recorded verifier decision for the pinned synthetic pair only. The sample
	// contains no real producer signature and cannot enter Request.Resume.
	recorded := func(_ context.Context, manifest, proof []byte, builder, issuer string) error {
		if !bytes.Equal(manifest, o[0].Manifest) || !bytes.Equal(proof, o[1].Layer) || builder != e.Builder || issuer != e.Issuer {
			return refused
		}
		return nil
	}
	return r.resume(ctx, s, recorded, nil)
}
