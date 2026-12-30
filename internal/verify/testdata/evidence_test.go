// Exercise the installed verifier with captured, unmodified Go test streams.
// This explicit test lives outside ./... because it consumes that suite's output.
package verify_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstalledEvidence(t *testing.T) {
	dir := os.Getenv("READINESS_RUNS")
	verifier, cli := os.Getenv("READINESS_VERIFY"), os.Getenv("READINESS_CLI")
	for _, path := range []string{dir, verifier, cli} {
		if !filepath.IsAbs(path) {
			t.Fatal("require absolute paths for the streams and both executables")
		}
	}
	t.Chdir(t.TempDir())
	check := func(stream []byte, code int, diagnostic string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), verifier, cli)
		cmd.Stdin = bytes.NewReader(stream)
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("want exit %d for %q, got %v: %s", code, diagnostic, err, diag.String())
		}
		if code == 0 {
			if out.String() != "Required promotion cases and installed controls passed\n" || diag.Len() != 0 {
				t.Fatal("missing installed success")
			}
		} else if out.Len() != 0 || !strings.Contains(diag.String(), diagnostic) {
			t.Fatalf("expected refusal %q, got %q", diagnostic, diag.String())
		}
	}
	for _, suite := range []string{"root", "race"} {
		raw, err := os.ReadFile(filepath.Join(dir, "O-"+suite))
		if err != nil {
			t.Fatal(err)
		}
		check(raw, 0, "")
		for _, replacement := range []string{
			`"Action":"fail","Action":"pass"`,
			`"Action":"fail","action":"pass"`,
			`"action":"pass"`,
			`"package":"other","Action":"pass"`,
			`"test":"other","Action":"pass"`,
			`"Test":null,"Action":"pass"`,
		} {
			edit := bytes.Replace(raw, []byte(`"Action":"pass"`), []byte(replacement), 1)
			check(edit, 1, "invalid test event")
		}
		var removed, skipped int
		// Edit one terminal event in a fresh copy. Keep the tests' run and
		// output records so they cannot substitute for a missed completion.
		offset := 0
		for line := range bytes.Lines(raw) {
			// Limit capacity so append cannot overwrite the original stream.
			before := raw[:offset:offset]
			offset += len(line)
			tail := raw[offset:]
			var event struct{ Package, Test, Action string }
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatal(err)
			}
			if event.Action != "pass" && event.Action != "skip" {
				continue
			}
			pkg := strings.TrimPrefix(event.Package, "github.com/stanimirivanov/registry-operations/")
			want := "missing package result " + pkg
			if event.Test != "" {
				want = "missing passing case " + pkg + "/" + event.Test
			}
			check(append(before, tail...), 1, want)
			removed++
			if event.Test != "" {
				if event.Action != "pass" {
					t.Fatalf("unexpected named skip %s", event.Test)
				}
				edit := bytes.Replace(line, []byte(`"Action":"pass"`), []byte(`"Action":"skip"`), 1)
				if bytes.Equal(edit, line) {
					t.Fatal("failed to inject named skip")
				}
				check(append(append(before, edit...), tail...), 1, pkg+"/"+event.Test+": skip")
				skipped++
			}
		}
		if removed != 283 || skipped != 275 {
			t.Fatalf("incomplete controls: %d omissions and %d skips", removed, skipped)
		}
		const pkg = "github.com/stanimirivanov/registry-operations/internal/promotion"
		event := func(action string) []byte {
			return []byte(fmt.Sprintf(`{"Package":%q,"Action":%q}`+"\n", pkg, action))
		}
		check(append(bytes.Clone(raw), event("pass")...), 1, "unexpected or repeated result")
		check(event("skip"), 1, pkg+"/: skip")
		check(event("fail"), 1, pkg+"/: fail")
		check([]byte(`{"Action":"build-fail","ImportPath":"broken"}`), 1, "build-fail")
		check(append(bytes.Clone(raw), event("run")...), 1, "unexpected test start")
		// A later failure must not be hidden by an earlier gap, or vice versa.
		skip := []byte(fmt.Sprintf(`{"Package":%q,"Test":"TestPreserveOriginalAcrossRetry","Action":"skip"}`+"\n", pkg))
		fail := []byte(fmt.Sprintf(`{"Package":%q,"Test":"TestUnknownOriginal","Action":"fail"}`+"\n", pkg))
		for _, mixed := range [][]byte{append(skip, fail...), append(fail, skip...)} {
			check(mixed, 1, pkg+"/TestUnknownOriginal: fail\n"+pkg+"/TestPreserveOriginalAcrossRetry: skip")
			check(mixed, 1, "missing passing case ")
		}
		check(raw, 0, "")
		fmt.Println("H7 installed", suite, removed, "omissions", skipped, "named skips, ambiguous events, duplicate, package skip and mixed failures refused, original restored")
	}
}
