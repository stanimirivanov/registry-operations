// Command verify checks the test event stream and the installed CLI outside the checkout.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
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
	decoder := json.NewDecoder(input)
	for {
		var event struct{ Action, Package, Test string }
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch event.Action {
		case "start", "run", "pause", "cont", "output", "bench":
			continue
		case "pass", "skip":
			key := result{event.Package, event.Test}
			want, ok := remaining[key]
			if !ok {
				return fmt.Errorf("unexpected or repeated result %s/%s", event.Package, event.Test)
			}
			if event.Action != want {
				return fmt.Errorf("%s/%s: %s", event.Package, event.Test, event.Action)
			}
			delete(remaining, key)
		default:
			return fmt.Errorf("%s/%s: %s", event.Package, event.Test, event.Action)
		}
	}
	for key := range remaining {
		pkg := strings.TrimPrefix(key.Package, module)
		if key.Test == "" {
			return fmt.Errorf("missing package result %s", pkg)
		}
		return fmt.Errorf("missing passing case %s/%s", pkg, key.Test)
	}
	return nil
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
