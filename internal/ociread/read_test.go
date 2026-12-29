package ociread

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

func TestReadBudget(t *testing.T) {
	for _, n := range []int{0, Limit} {
		b := bytes.Repeat([]byte("x"), n)
		got, err := Read(bytes.NewReader(b), n)
		if err != nil || !bytes.Equal(got, b) {
			t.Fatal(n, err)
		}
		excess := bytes.NewReader(append(b, 'x', 'y'))
		if got, err = Read(excess, n); err == nil || got != nil || excess.Len() != 1 {
			t.Fatal("reader failed to stop at first excess byte", n)
		}
	}
	for _, n := range []int{-1, Limit + 1} {
		if _, err := Read(bytes.NewReader(nil), n); err == nil {
			t.Fatal("accepted invalid budget", n)
		}
	}
}
func TestBoundedCommand(t *testing.T) {
	if os.Getenv("RO40_OUTPUT_CHILD") == "yes" {
		os.Stdout.Write([]byte("data"))
		os.Exit(0)
	}
	for _, size := range []int{4, 3} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBoundedCommand$")
		cmd.Env = []string{"RO40_OUTPUT_CHILD=yes"}
		got, err := Command(t.Context(), cmd, size)
		if size == 4 {
			if err != nil || string(got) != "data" {
				t.Fatal("complete response", err)
			}
		} else if err == nil || got != nil {
			t.Fatal("accepted excess command output")
		}
		if cmd.ProcessState == nil {
			t.Fatal("command was not reaped")
		}
	}
}
