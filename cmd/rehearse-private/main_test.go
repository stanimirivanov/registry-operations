package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstalledRehearsal(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "rehearse")
	if out, err := exec.Command("go", "build", "-trimpath", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	read := func(name string) []byte {
		b, err := os.ReadFile("../../internal/promotion/testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	store := filepath.Join(dir, "session")
	if err := os.Mkdir(store, 0700); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "inputs")
	if err := os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(input, name+".json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	access := read("access")
	put("access", access)
	put("readback", read("readback"))
	run := func(mode string, ok bool, count int) {
		t.Helper()
		cmd := exec.Command(exe, mode, input, store)
		cmd.Dir = dir
		cmd.Env = []string{"TZ=UTC"}
		out, err := cmd.Output()
		files, e := os.ReadDir(store)
		if (!ok && (len(out) != 0 || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1)) || (err == nil) != ok || e != nil || len(files) != count || ok != bytes.Contains(out, []byte("557e28af276cdf7e6e7ad90d8563b393ff37b4c265438d3f9d81e7c960c93181")) {
			t.Fatal(mode, err, string(out), files, e)
		}
	}
	run("recover", false, 0)
	put("readback", append(read("readback"), 10))
	run("stage", false, 0)
	put("readback", read("readback"))
	for _, field := range []string{"registry-operations", "31ac40bb", "201", "true", "candidate-read", "qualification-a"} {
		put("access", bytes.Replace(access, []byte(field), []byte("0"), 1))
		run("stage", false, 0)
		put("access", access)
	}
	const descriptor = "sha256:03539d4bbbc66a5fc8c40c1ce4122d4147bb0b4f7f8537d887737f3296d66683"
	last := filepath.Join(store, descriptor+"-provenance")
	if err := os.WriteFile(last, []byte("competing"), 0600); err != nil {
		t.Fatal(err)
	}
	run("stage", false, 1)
	if b, err := os.ReadFile(last); err != nil || string(b) != "competing" {
		t.Fatal("overwritten destination")
	}
	if err := os.Remove(last); err != nil {
		t.Fatal(err)
	}
	run("stage", true, 5)
	if err := os.Remove(filepath.Join(input, "readback.json")); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		path := filepath.Join(store, file.Name())
		info, err := file.Info()
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			after, err := os.Stat(path)
			data, readErr := os.ReadFile(path)
			if err != nil || readErr != nil || !os.SameFile(info, after) || info.ModTime() != after.ModTime() || !bytes.Equal(b, data) {
				t.Errorf("replayed %s", path)
			}
		})
	}
	run("recover", true, 5)
	link := filepath.Join(dir, "alias")
	if err := os.Link(last, link); err != nil {
		t.Fatal(err)
	}
	run("recover", false, 5)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	run("recover", true, 5)
}
