package retained

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestReaderChild(t *testing.T) {
	if os.Getenv("RO40_CHILD") != "yes" {
		return
	}
	if err := os.WriteFile(os.Getenv("RO40_PID"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		os.Exit(3)
	}
	fmt.Print("x")
	if os.Getenv("RO40_COMPLETE") == "yes" {
		os.Exit(0)
	}
	if os.Getenv("RO40_CLOSE") == "true" {
		os.Stdout.Close()
	}
	time.Sleep(4 * time.Second)
	os.Exit(0)
}
func TestDeadlineAndReaping(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(strconv.FormatBool(closed), func(t *testing.T) {
			pidFile := t.TempDir() + "/pid"
			t.Setenv("RO40_CHILD", "yes")
			t.Setenv("RO40_PID", pidFile)
			t.Setenv("RO40_CLOSE", strconv.FormatBool(closed))
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			started := time.Now()
			raw, err := readCommand(ctx, 1, os.Args[0], "-test.run=^TestReaderChild$")
			// Allow 1.7 s of scheduling margin but reject a natural four-second exit.
			if elapsed := time.Since(started); elapsed >= 2*time.Second {
				t.Errorf("300 ms read deadline returned after %v", elapsed)
			}
			if !errors.Is(err, context.DeadlineExceeded) || raw != nil {
				t.Fatalf("expected timeout, got %v", err)
			}
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(string(b))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = syscall.Wait4(pid, nil, syscall.WNOHANG, nil); !errors.Is(err, syscall.ECHILD) {
				t.Fatalf("child not reaped: %v", err)
			}
		})
	}
}

func TestCompletedRead(t *testing.T) {
	t.Setenv("RO40_CHILD", "yes")
	t.Setenv("RO40_COMPLETE", "yes")
	t.Setenv("RO40_PID", t.TempDir()+"/pid")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	raw, err := readCommand(ctx, 1, os.Args[0], "-test.run=^TestReaderChild$")
	if err != nil || string(raw) != "x" {
		t.Fatal("failed complete response", err)
	}
}
