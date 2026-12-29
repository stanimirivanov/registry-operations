package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstalledReplay(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "registry-qualification")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for _, name := range []string{"alias", "delete", "provision", "bootstrap"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			run := func(data []byte, pass bool) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), bin, name)
				cmd.Dir = t.TempDir()
				cmd.Env = []string{"PATH="}
				cmd.Stdin = bytes.NewReader(data)
				out, err := cmd.CombinedOutput()
				if (err == nil) != pass || !pass && string(out) != "qualification refused\n" {
					t.Fatal(err, string(out))
				}
			}
			run(b, true)
			for _, key := range []string{"phase", "package", "reader", "actor", "observed"} {
				old := []byte(`"` + key + `":"`)
				run(bytes.Replace(b, old, append(old, '!'), 1), false)
			}
			switch name {
			case "delete":
				run(bytes.Replace(b, []byte("403"), []byte("204"), 1), false)
				run(bytes.Replace(b, []byte("204"), []byte("403"), 1), false)
				run(bytes.Replace(b, []byte("403"), []byte("404"), 1), true)
			case "alias":
				run(bytes.Replace(b, []byte("absent"), []byte("sha256:d22c495257be1bf0c1fb7e35b2248ac8bd331d0e45eab6d1e4404052537f0a71"), 1), true)
			case "provision":
				run(bytes.Replace(b, []byte(`"attempt":1`), []byte(`"attempt":2`), 1), false)
			case "bootstrap":
				grant := []byte(`[{"phase":"grant-test","actor":"operations","package":"registry-qualification-a-bootstrap/visibility","visibility":"public","tag":"fixture-76-1","resolved":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","reader":"packages-read","observed":"visibility fixture-76-1\n","run":76,"attempt":1}]`)
				run(grant, true)
				run(bytes.Replace(grant, []byte("grant-test"), []byte("retained"), 1), false)
				run(bytes.Replace(b, bytes.Repeat([]byte("b"), 64), bytes.Repeat([]byte("a"), 64), 1), false)
				run(bytes.Replace(b, []byte("private"), []byte("public"), 1), false)
			}
			run(b, true)
		})
	}
}
