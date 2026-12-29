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

func TestReadbackBoundsOriginalRunAcrossUnknownStart(t *testing.T) {
	// The original completion remains 71/2, but only 71/1 has a known start.
	partial := bytes.Replace(example, []byte("2026-12-28T10:02:00Z"), nil, 1)
	otherRun := bytes.Replace(partial, []byte(`"readback": {
      "run": 71`), []byte(`"readback": {
      "run": 73`), 1)
	withStart := func(start string) []byte {
		return bytes.Replace(otherRun, []byte("10:00:00Z"), []byte(start), 1)
	}
	for _, start := range []string{"10:00:00Z", "10:03:00Z", "12:03:00+02:00"} {
		result, err := resolveSigned(t, withStart(start))
		original, known := result.Original()
		if err != nil || !known || original.Time != "" || result.Readback().Run != 73 {
			t.Fatalf("valid earlier start %s: %v", start, err)
		}
	}
	refuseRecord(t, withStart("10:04:00Z"))
	refuseRecord(t, withStart("12:03:00.000000001+02:00"))

	// Attempt 3 follows the original, so the readback in run 73 cannot bound it.
	retry := bytes.Replace(otherRun, []byte(`"run": 72, "attempt": 1`), []byte(`"run": 71, "attempt": 3`), 1)
	if _, err := resolveSigned(t, retry); err != nil {
		t.Fatal("later retry rejected", err)
	}
}

func TestTimestampProfile(t *testing.T) {
	const start = "2026-12-28T10:02:00Z"
	const read = "2026-12-28T10:03:00Z"
	times := func(a, b string) []byte {
		data := bytes.Replace(example, []byte(read), []byte(b), 1)
		return bytes.Replace(data, []byte(start), []byte(a), 1)
	}
	t.Run("subnanosecond inversion", func(t *testing.T) {
		refuseRecord(t, times("2026-12-28T10:03:00.0000000002Z", "2026-12-28T10:03:00.0000000001Z"))
	})
	for name, value := range map[string]string{
		"ten digits":             "2026-12-28T10:03:00.0000000000Z",
		"comma":                  "2026-12-28T10:03:00,1Z",
		"offset hour":            "2026-12-29T10:03:00+24:00",
		"negative offset hour":   "2026-12-27T10:03:00-24:00",
		"offset minute":          "2026-12-28T11:03:00+00:60",
		"negative offset minute": "2026-12-28T09:03:00-00:60",
		"single hour digit":      "2026-12-28T9:03:00-01:00",
		"leap second":            "2026-12-28T10:02:60Z",
		"invalid date":           "2026-02-29T10:03:00Z",
	} {
		t.Run(name+"/attempt", func(t *testing.T) { refuseRecord(t, times(value, "2026-12-28T10:03:01Z")) })
		t.Run(name+"/readback", func(t *testing.T) { refuseRecord(t, times(start, value)) })
	}
	for _, pair := range [][2]string{
		{"2026-12-28T10:03:00.1Z", "2026-12-28T10:03:00.100000000Z"},
		{"2026-12-28T05:03:00.999999998-05:00", "2026-12-28T12:03:00.999999999+02:00"},
		{"2026-12-29T10:02:00+23:59", "2026-12-27T10:04:00-23:59"},
	} {
		result, err := resolveSigned(t, times(pair[0], pair[1]))
		original, known := result.Original()
		if err != nil || !known || original.Time != pair[0] || result.Readback().Time != pair[1] {
			t.Fatalf("valid timestamps %v: %v", pair, err)
		}
	}
	refuseRecord(t, times("2026-12-28T05:03:00.999999999-05:00", "2026-12-28T12:03:00.999999998+02:00"))
}

// Enumerate complete timelines first, then hide any subset of the starts.
// A partial history is possible if at least one complete timeline explains it.
func TestPartialTimelines(t *testing.T) {
	retry := bytes.Replace(example, []byte(`"run": 72, "attempt": 1`), []byte(`"run": 71, "attempt": 3`), 1)
	times := []string{"", "2026-12-28T10:02:59Z", "2026-12-28T10:03:00Z", "2026-12-28T10:03:01Z"}
	for _, sameRun := range []bool{true, false} {
		data := retry
		if !sameRun {
			data = bytes.Replace(data, []byte(`"readback": {
      "run": 71`), []byte(`"readback": {
      "run": 73`), 1)
		}
		// Readback at tick 2 must follow the original. Only a readback
		// in that run must also precede the retry.
		possible := map[[3]int]bool{}
		for a := 1; a <= 2; a++ {
			for b := a; b <= 2; b++ {
				for c := b; c <= 3; c++ {
					if sameRun && c < 2 {
						continue
					}
					for mask := 0; mask < 8; mask++ {
						starts := [3]int{a, b, c}
						for i := range starts {
							if mask&(1<<i) != 0 {
								starts[i] = 0
							}
						}
						possible[starts] = true
					}
				}
			}
		}
		for n := 0; n < 64; n++ {
			starts := [3]int{n / 16, n / 4 % 4, n % 4}
			payload := data
			for i, old := range []string{"2026-12-28T10:00:00Z", "2026-12-28T10:02:00Z", "2026-12-28T11:00:00Z"} {
				payload = bytes.Replace(payload, []byte(old), []byte(times[starts[i]]), 1)
			}
			if !possible[starts] {
				refuseRecord(t, payload)
				continue
			}
			if _, err := resolveSigned(t, payload); err != nil {
				t.Fatalf("valid starts %v, same run %v: %v", starts, sameRun, err)
			}
		}
	}
}
