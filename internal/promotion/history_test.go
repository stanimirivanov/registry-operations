package promotion_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/stanimirivanov/registry-operations/internal/promotion"
)

func TestPreserveOriginalAcrossRetry(t *testing.T) {
	key, record := control(t)
	result, err := recoverExample(t, key, record)
	if err != nil {
		t.Fatal(err)
	}
	original, known := result.Original()
	if !known || original.Run != 71 || original.Attempt != 2 || original.Actor != "offline-writer" || original.Time != "2026-12-28T10:02:00Z" {
		t.Fatal("original completion attempt lost")
	}
	history := result.Attempts()
	if len(history) != 3 || !slices.Equal(history[0].Failed, []string{"enrollment"}) ||
		!slices.Equal(history[1].Copied, []string{"enrollment", "installer", "provenance"}) ||
		history[2].Run != 72 || len(history[2].Copied) != 0 || len(history[2].Reused) != 4 {
		t.Fatal("lost partial copy, completion or zero-copy retry")
	}
	if got := result.Readback(); got.Time != "2026-12-28T10:03:00Z" || got.Evidence != "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff" {
		t.Fatal("lost independent readback evidence")
	}
}

func TestUnknownOriginal(t *testing.T) {
	start := bytes.Index(example, []byte(`"attempts":`))
	end := bytes.Index(example, []byte(`"mappings":`))
	recovered := bytes.Replace(example, example[start:end], []byte(`
        "attempts": [],
        "completion": {
          "original": null,
          "readback": {
            "run": 73, "attempt": 1, "actor": "later-observer", "time": "2026-12-28T12:00:00Z",
            "operationsRevision": "3333333333333333333333333333333333333333",
            "evidence": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
          },`), 1)
	result, err := resolveSigned(t, recovered)
	if err != nil {
		t.Fatal(err)
	}
	if got, known := result.Original(); known || got != (promotion.Observation{}) || len(result.Attempts()) != 0 {
		t.Fatal("later observation fabricated original facts")
	}
	if result.Readback().Actor != "later-observer" || result.Mappings()[1].Retained == "" {
		t.Fatal("lost later evidence")
	}
}

func TestRequireConsistentHistory(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"earlier attempt after readback", "10:00:00", "10:04:00"},
		{"earlier attempt after next start", "10:00:00", "10:02:01"},
		{"readback from failed attempt", `"attempt": 2, "actor": "offline-writer", "time": "2026-12-28T10:03`, `"attempt": 1, "actor": "offline-writer", "time": "2026-12-28T10:03`},
		{"ambiguous attempt", `"run": 72, "attempt": 1`, `"run": 71, "attempt": 1`},
		{"unknown original link", `"original": {"run": 71`, `"original": {"run": 70`},
		{"failed original", `"original": {"run": 71, "attempt": 2}`, `"original": {"run": 71, "attempt": 1}`},
		{"missing effect", `"reused": ["workload"]`, `"reused": []`},
		{"conflicting effect", `"failed": ["enrollment"]`, `"failed": ["workload"]`},
		{"unexpected effect", `"failed": ["enrollment"]`, `"failed": ["other"]`},
		{"invalid operations revision", "11111111", "not-a-sh"},
		{"invalid attempt time", "10:02:00", "10:62:00"},
		{"readback actor conflict", `"actor": "offline-writer", "time": "2026-12-28T10:03`, `"actor": "other", "time": "2026-12-28T10:03`},
		{"readback time", "10:03:00", "10:99:00"},
		{"readback before attempt", "10:03:00", "10:01:00"},
		{"missing evidence", "sha256:ffffff", "no-evidence:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refuseRecord(t, bytes.Replace(example, []byte(tc.from), []byte(tc.to), 1))
		})
	}
}

func TestPartialOriginal(t *testing.T) {
	partial := bytes.Replace(example, []byte(`"actor": "offline-writer", "time": "2026-12-28T10:02:00Z"`), []byte(`"actor": "", "time": ""`), 1)
	result, err := resolveSigned(t, partial)
	if err != nil {
		t.Fatal(err)
	}
	original, known := result.Original()
	if !known || original.Run != 71 || original.Attempt != 2 || original.Actor != "" || original.Time != "" {
		t.Fatal("filled unknown original facts from readback")
	}
}

func TestPreserveAuthenticatedHistory(t *testing.T) {
	key, record := control(t)
	result, err := recoverExample(t, key, record)
	if err != nil {
		t.Fatal(err)
	}
	attempts := result.Attempts()
	attempts[0].Failed[0] = "changed"
	attempts[1].Copied[0] = "changed"
	attempts[2].Reused[0] = "changed"
	attempts[1].Actor = "changed"
	again := result.Attempts()
	if again[0].Failed[0] != "enrollment" || again[1].Copied[0] != "enrollment" ||
		again[2].Reused[0] != "installer" || again[1].Actor != "offline-writer" {
		t.Error("a caller changed authenticated evidence")
	}
}

func TestReadbackWithMissingAttempt(t *testing.T) {
	prefix, attempts, ok := bytes.Cut(example, []byte(`"attempts": [`))
	_, remaining, found := bytes.Cut(attempts, []byte("},"))
	if !ok || !found {
		t.Fatal("missing example history")
	}
	partial := bytes.Join([][]byte{prefix, remaining}, []byte(`"attempts": [`))
	if _, err := resolveSigned(t, partial); err != nil {
		t.Fatal("missing failed attempt must be allowed", err)
	}

	before, read, ok := bytes.Cut(partial, []byte(`"readback":`))
	if !ok {
		t.Fatal("missing readback")
	}
	withReadback := func(id string) []byte {
		changed := bytes.Replace(read, []byte(`"run": 71, "attempt": 2`), []byte(id), 1)
		return bytes.Join([][]byte{before, changed}, []byte(`"readback":`))
	}
	earlier := withReadback(`"run": 71, "attempt": 1`)
	refuseRecord(t, earlier)
	refuseRecord(t, bytes.Replace(earlier, []byte("2026-12-28T10:02:00Z"), nil, 1))
	for _, id := range []string{`"run": 71, "attempt": 3`, `"run": 70, "attempt": 1`} {
		if _, err := resolveSigned(t, withReadback(id)); err != nil {
			t.Fatalf("valid readback %s: %v", id, err)
		}
	}
}

func TestRetryAfterReadback(t *testing.T) {
	retry := bytes.Replace(example, []byte(`"run": 72, "attempt": 1`), []byte(`"run": 71, "attempt": 3`), 1)
	refuseRecord(t, bytes.Replace(retry, []byte("11:00:00Z"), []byte("10:02:30Z"), 1))
	for _, when := range []string{"", "2026-12-28T10:03:00Z", "2026-12-28T12:04:00+02:00"} {
		result, err := resolveSigned(t, bytes.Replace(retry, []byte("2026-12-28T11:00:00Z"), []byte(when), 1))
		if err != nil || result.Attempts()[2].Time != when {
			t.Fatalf("valid retry time %q: %v", when, err)
		}
	}
}
