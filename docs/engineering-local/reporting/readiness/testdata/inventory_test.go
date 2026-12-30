// Independent inventory for local replay and H7 reporting. The required
// verification workflow runs internal/verify separately.
package reporting_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Frozen independently of the stream being evaluated. See H7's local
// inventories. A change to this test population needs a new assessment.
const (
	testsSHA    = "7d86a5128d730fcb7fc6bbb96ef4df4262bd9773a88da488e31742a226e908ae"
	packagesSHA = "998aabeb8aeb43c78bd06e651fce2e8a319caa0e6d08b53b2d889153e2dfdd7b"
)

type result struct{ Package, Test, Action string }

func readResults(t *testing.T, path string) ([]result, [32]byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("missing event file", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var rows []result
	for {
		var r result
		err := dec.Decode(&r)
		if err == io.EOF {
			break
		}
		if err != nil || r.Package == "" || r.Action == "" || strings.ContainsAny(r.Package+r.Test, " \t\r\n") {
			t.Fatalf("invalid Go event in %s at byte %d", path, dec.InputOffset())
		}
		switch r.Action {
		case "pass", "fail", "skip":
			rows = append(rows, r)
		case "run", "start", "output", "pause", "cont", "bench":
		default:
			t.Fatalf("unexpected action %q", r.Action)
		}
	}
	return rows, sha256.Sum256(data)
}

func digest(rows []string) string {
	slices.Sort(rows)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(rows, "\n")+"\n")))
}

// The full inventories bind package names as well as tests. Only the
// no-test package recorded by H7 earns a package-level '?'.
func verdict(rows []result) string {
	var named, packages []string
	for _, r := range rows {
		switch {
		case r.Action == "fail":
			return "fail"
		case r.Test != "" && r.Action == "pass":
			named = append(named, r.Package+" "+r.Test)
		case r.Test != "":
			named = append(named, r.Package+" "+r.Test+" "+r.Action)
		case r.Action == "skip":
			packages = append(packages, r.Package+" ?")
		default:
			packages = append(packages, r.Package+" ok")
		}
	}
	if len(named) != 275 || len(packages) != 8 || digest(named) != testsSHA || digest(packages) != packagesSHA {
		return "blocked"
	}
	return "pass"
}

func TestInventory(t *testing.T) {
	dir := os.Getenv("READINESS_RUNS")
	if !filepath.IsAbs(dir) {
		t.Fatal("blocked: set READINESS_RUNS to the absolute capture directory")
	}
	var first [32]byte
	for _, suite := range []string{"root", "race"} {
		rows, sum := readResults(t, filepath.Join(dir, "O-"+suite))
		if first == sum {
			t.Fatal("blocked: repeated stream")
		}
		first = sum
		if got := verdict(rows); got != "pass" {
			t.Fatalf("%s: %s", suite, got)
		}
		for i, r := range rows {
			without := slices.Delete(slices.Clone(rows), i, i+1)
			if verdict(without) != "blocked" {
				t.Fatalf("accepted omission of %v", r)
			}
			if r.Test != "" {
				rows[i].Action = "skip"
				if verdict(rows) != "blocked" {
					t.Fatalf("accepted skip of %v", r)
				}
				rows[i] = r
			}
		}
		if verdict(append(slices.Clone(rows), rows[0])) != "blocked" {
			t.Fatal("accepted duplicate")
		}
		if verdict(append(slices.Clone(rows[1:]), result{Package: rows[0].Package, Action: "fail"})) != "fail" {
			t.Fatal("missing evidence masked failure")
		}
		if verdict(rows) != "pass" {
			t.Fatal("restoration failed")
		}
		t.Logf("%s %x: 275 named passes, 8 packages, all removals and named skips detected", suite, sum)
	}
}
