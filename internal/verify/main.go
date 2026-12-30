// Command verify checks the test event stream and the installed CLI outside the checkout.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

const module = "github.com/stanimirivanov/registry-operations/"

type result struct{ Package, Test string }

func evidence(input io.Reader) error {
	// Keep package and test separate. A slash in a subtest name is data.
	remaining := map[result]string{
		{module + "internal/verify", ""}: "skip", // Only package without test files.
	}
	for pkg, tests := range required {
		remaining[result{module + pkg, ""}] = "pass"
		for _, test := range tests {
			remaining[result{module + pkg, test}] = "pass"
		}
	}
	// Keep scanning after a gap. A later known failure takes precedence,
	// and a failing stream must still identify its missing completions.
	var failures, gaps []string
	scan := bufio.NewScanner(input)
	for scan.Scan() {
		var fields strictjson.Fields
		var key result
		var action string
		if strictjson.Decode(scan.Bytes(), &fields) != nil || !fields.Read("Action", &action) {
			gaps = append(gaps, "invalid test event")
			continue
		}
		// Build events can identify an import path instead of a test package.
		if action == "build-fail" {
			failures = append(failures, "build-fail")
			continue
		}
		if !fields.Read("Package", &key.Package) || key.Package == "" || !fields.Optional("Test", &key.Test) ||
			(fields["Test"] != nil && key.Test == "") || strings.ContainsAny(key.Package+key.Test, " \t\r\n") {
			gaps = append(gaps, "invalid test event")
			continue
		}
		want, ok := remaining[key]
		switch action {
		case "pause", "cont", "output", "bench":
			continue
		case "start", "run":
			if !ok || (action == "start") != (key.Test == "") {
				gaps = append(gaps, "unexpected test start")
			}
			continue
		case "fail":
			failures = append(failures, fmt.Sprintf("%s/%s: %s", key.Package, key.Test, action))
		case "pass", "skip":
			if !ok {
				gaps = append(gaps, fmt.Sprintf("unexpected or repeated result %s/%s: %s", key.Package, key.Test, action))
			} else if action != want {
				gaps = append(gaps, fmt.Sprintf("%s/%s: %s", key.Package, key.Test, action))
			}
		default:
			gaps = append(gaps, "invalid test event")
			continue
		}
		delete(remaining, key)
	}
	if scan.Err() != nil {
		gaps = append(gaps, "unreadable test stream")
	}
	for key := range remaining {
		pkg := strings.TrimPrefix(key.Package, module)
		if key.Test == "" {
			gaps = append(gaps, "missing package result "+pkg)
		} else {
			gaps = append(gaps, "missing passing case "+pkg+"/"+key.Test)
		}
	}
	if len(failures)+len(gaps) == 0 {
		return nil
	}
	slices.Sort(gaps)
	return errors.New(strings.Join(append(failures, gaps...), "\n"))
}

func installed(binary string) error {
	path, err := filepath.Abs(binary)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "promotion-controls-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, tc := range []struct {
		args   []string
		code   int
		reason string
	}{
		{[]string{"--help"}, 0, "--preview-checkout"},
		{[]string{"--preview-checkout", "."}, 1, "proof bundle differs from the Operations receipt"},
		{[]string{"--preview-checkout", ".", "another-digest"}, 2, "no digest overrides"},
		{[]string{"--promote-checkout", ".", "--argo-id", "absent", "--releases-id", "2"}, 2, "--argo-id"},
		{[]string{"--promote-checkout", ".", "--argo-id", "1", "--releases-id", "absent"}, 2, "--releases-id"},
		{[]string{"--promote-checkout", ".", "--argo-id", "1", "--releases-id", "2"}, 1, "frozen"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, path, tc.args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + dir, "HOME=" + dir}
		if len(tc.args) == 2 {
			cmd.Stdin = strings.NewReader("unreviewed bundle")
		}
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		err := cmd.Run()
		cancel()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
			return fmt.Errorf("%v unexpected exit: %v", tc.args, err)
		}
		if tc.code == 0 {
			if !strings.Contains(out.String(), tc.reason) || diag.Len() != 0 {
				return fmt.Errorf("unexpected help output")
			}
		} else if out.Len() != 0 || !strings.Contains(diag.String(), tc.reason) {
			return fmt.Errorf("%v unexpected refusal", tc.args)
		}
	}
	return nil
}
func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected installed binary path")
	}
	if err := evidence(os.Stdin); err != nil {
		log.Fatal(err)
	}
	if err := installed(os.Args[1]); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Required promotion cases and installed controls passed")
}
