//go:build h7

package reporting_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestLive applies the frozen expectations to new observations. The historical
// report revision is never used as the identity of this checkout.
func TestLive(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	head := git("rev-parse", "HEAD")
	if head != os.Getenv("H7_SHA") || git("status", "--porcelain") != "" {
		t.Fatal("wrong or dirty checkout")
	}
	if runtime.Version() != "go1.27.3" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Getenv("GOPROXY") != "off" || os.Getenv("GOWORK") != "off" {
		t.Fatal("unexpected build environment")
	}
	fmt.Println("H7 source", head, git("rev-parse", "HEAD^{tree}"), runtime.Version(), runtime.GOOS, runtime.GOARCH)
	for file, want := range map[string]string{
		"docs/engineering-local/reporting/h6/record.json":             "97da4a346c556ac4c96f984f1b132df09df0c3a065442a8bf343922b94484c06",
		"docs/engineering-local/reporting/h6/results.md":              "1e99ee472b50ef1d6b16ff4dac612a78ff22fc226f8ea3ae297aea2eb04bd36f",
		"docs/engineering-local/reporting/h6/testdata/report_test.go": "6f2548f1b86672a5456da462633d5d0a82bc4f71def72288eb08c491495cd5a0",
		"docs/engineering-local/reporting/testdata/attempts_test.go":  "28c3440f21d8c2d6a02a680a16906b6266d12cae5b640ee2c7ca0fbe6013cb35",
		"go.mod":                      "a31ce807c9fe46398a9a8bdfea98c712dd8701ee06ddb3893949a7fa3f327428",
		"go.sum":                      "54a1620c97992c5cc100179a82d972ddc9f6632bec5d518998dce73c8b601863",
		"internal/verify/main.go":     "c7cdf9d02ba0971cedbf495f9a8d7938e3cef2170e0eeb56c6819eb2074ebb17",
		"internal/verify/required.go": "de1e13667c30faa41d520429c251bc1119c7967861c760eb74e2689c022ff387",
		"internal/verify/testdata/evidence_test.go":                             "1a77ab71b40b1468e71e8d140f3274fb9235b942a43227c4da68d8641034f412",
		".github/workflows/perfeng-promotion.yml":                               "eb7735a1890010abff680b56f356d2301e1bdfa6a9f56ca3108cff1630c4aeec",
		".github/workflows/perfeng-checkout-promotion.yml":                      "304bd2a6a2fb18077608e6938154888535bcf5057a0b94bd4f8c8bca07b598b8",
		"docs/engineering-local/reporting/readiness/testdata/inventory_test.go": "5e027618137b7486f79b7a2d9aa92e145f2a8120bab1b9000c9fe7b3e14319b2",
		"docs/engineering-local/reporting/readiness/testdata/proof_test.go":     "cc4458cad399d1fe70f0afb16391b7e5693796e89f5880983c62adf08f3b2ba7",
	} {
		got := fmt.Sprintf("%x", sha256.Sum256(read(t, filepath.Join(root, file))))
		if got != want {
			t.Fatalf("changed input %s", file)
		}
		fmt.Println("H7 input", file, got)
	}
	dir := t.TempDir()
	// Add the synthetic observer only to these child tests. Neither root suite
	// nor the installed verifier may see a changed package.
	dest := filepath.Join(root, "internal/promotion/attempts_test.go")
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("observer path occupied")
	}
	hook := filepath.Join(root, "docs/engineering-local/reporting/testdata/attempts_test.go")
	overlay := filepath.Join(dir, "observer.json")
	mapping, err := json.Marshal(map[string]map[string]string{"Replace": {dest: hook}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlay, mapping, 0600); err != nil {
		t.Fatal(err)
	}
	invoke := func(name string) *exec.Cmd {
		args := []string{"test", "-overlay", overlay, "-count=1", "-json"}
		if name == "unavailable" {
			args = append(args, "-skip", "^TestPreserveOriginalAcrossRetry$")
		}
		args = append(args, "-run", "^(TestPreserveOriginalAcrossRetry|TestUnknownOriginal|TestH5Attempts)$", "./internal/promotion")
		cmd := exec.CommandContext(t.Context(), "go", args...)
		inject := ""
		if name == "fault" {
			inject = "1"
		}
		cmd.Env = append(os.Environ(), "H5_INJECT="+inject)
		return cmd
	}
	var actual []run
	for _, name := range []string{"complete", "fault", "unavailable", "restored"} {
		cmd := invoke(name)
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		events, err := cmd.Output()
		if cmd.ProcessState == nil {
			t.Fatal(err)
		}
		code := cmd.ProcessState.ExitCode()
		if (name == "fault" && code != 1) || (name != "fault" && code != 0) {
			t.Fatalf("%s: unexpected exit %d: %s", name, code, stderr.String())
		}
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), events, 0600); err != nil {
			t.Fatal(err)
		}
		states, messages := observe(t, dir, name)
		verdict, gaps := decide(states)
		actual = append(actual, run{Scenario: name, Verdict: verdict, Exit: code, Outcomes: states, Gaps: gaps, Messages: messages})
	}
	// Recheck the human summary, expected messages, missing rows and terminal
	// actions using the same verifier as a local H6 replay.
	t.Setenv("H6_RUNS", dir)
	if !t.Run("reference", TestReport) || t.Failed() {
		return
	}
	for _, r := range actual {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("H7 control", string(data))
	}
	if git("status", "--porcelain") != "" || git("rev-parse", "HEAD") != head {
		t.Fatal("checkout changed")
	}
	fmt.Println("H7 controls verified", head)
}

// Decode only the pinned Go tool's event format. Require exact member names
// and reject duplicate keys before taking any credit for a passing action.
type testEvent struct {
	Package, Action, Time, Output, OutputType string
	Test                                      jsontext.Value
	Elapsed                                   float64
}

func completions(t *testing.T, suite string, raw []byte) ([]string, int) {
	t.Helper()
	var rows []string
	count := 0
	for line := range bytes.Lines(raw) {
		var event testEvent
		if jsonv2.Unmarshal(line, &event, jsonv2.RejectUnknownMembers(true)) != nil || event.Package == "" {
			t.Fatalf("%s: invalid test event", suite)
		}
		var name string
		if event.Test != nil && (jsonv2.Unmarshal(event.Test, &name) != nil || name == "") {
			t.Fatalf("%s: invalid test name", suite)
		}
		if strings.ContainsAny(event.Package+name, " \t\r\n") {
			t.Fatalf("%s: invalid result identity", suite)
		}
		switch event.Action {
		case "start", "run", "pause", "cont", "output", "bench":
			continue
		case "skip", "pass":
			if name != "" {
				if event.Action == "skip" {
					t.Fatalf("skipped %s %s", event.Package, name)
				}
				count++
			}
			rows = append(rows, event.Package+" "+name+" "+event.Action)
		default:
			t.Fatalf("%s: failed or unknown action %q", suite, event.Action)
		}
	}
	slices.Sort(rows)
	return rows, count
}

// Run only after a failed job step. Keep the original nonzero status and
// report observed failures without copying arbitrary test output into CI.
func TestFailureReport(t *testing.T) {
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	for _, suite := range []string{"root", "race", "supplement"} {
		raw, err := os.ReadFile(filepath.Join(dir, suite))
		if err != nil || len(raw) == 0 {
			t.Logf("%s: no capture", suite)
			continue
		}
		for line := range bytes.Lines(raw) {
			var event struct{ Package, Test, Action string }
			if jsonv2.Unmarshal(line, &event) != nil {
				t.Logf("%s: invalid event", suite)
				continue
			}
			switch event.Action {
			case "fail", "build-fail", "skip":
				t.Logf("%s: %s %q %q", suite, event.Action, event.Package, event.Test)
			}
		}
	}
}

func profile(t *testing.T, suite string) []byte {
	t.Helper()
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	return read(t, filepath.Join(dir, suite))
}

// Bind both suites independently to the reviewed pre-revision inventory,
// including every package result and the exact no-test package exceptions.
func TestProfiles(t *testing.T) {
	const want = 275
	const inventory = "48768579088edaa2f70f1edd4cf001ac3548b8aec34d43747feda308c0132231"
	var first [32]byte
	for _, suite := range []string{"root", "race"} {
		raw := profile(t, suite)
		sum := sha256.Sum256(raw)
		if suite == "race" && first == sum {
			t.Fatal("repeated profile stream")
		}
		first = sum
		rows, count := completions(t, suite, raw)
		if count != want || len(slices.Compact(slices.Clone(rows))) != len(rows) {
			t.Fatalf("%s: got %d names, expected %d unique completions", suite, count, want)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(rows, "\n")+"\n")))
		if digest != inventory {
			t.Fatalf("%s: unexpected test or package inventory %s", suite, digest)
		}
		for _, row := range rows {
			fmt.Println("H7 result", suite, row)
		}
		fmt.Println("H7 inventory", suite, count, len(rows)-count, digest)
	}
}

// A successful parent cannot supply evidence for an unobserved child.
func requirePasses(t *testing.T, suite string, raw []byte, pkg string, names []string) {
	t.Helper()
	got, _ := completions(t, suite, raw)
	want := []string{pkg + "  pass"}
	for _, name := range names {
		want = append(want, pkg+" "+name+" pass")
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: incomplete or unexpected results %q", suite, got)
	}
}

func TestSupplement(t *testing.T) {
	const pkg = "github.com/stanimirivanov/registry-operations/docs/engineering-local/reporting/readiness/testdata"
	names := []string{"TestInventory", "TestProof", "TestProof/original", "TestProof/identity", "TestProof/issuer", "TestProof/signature", "TestProof/restored"}
	requirePasses(t, "supplement", profile(t, "supplement"), pkg, names)
	fmt.Println("H7 supplement pass", names)
}
