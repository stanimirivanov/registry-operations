package promotion

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func session(t *testing.T) (Request, Offline, authenticator) {
	t.Helper()
	r, x, v := sample()
	return r, recording(t, r, x), v
}

func recording(t *testing.T, r Request, x Replay) Offline {
	// Deterministic disposable custody for the subprocess. No project signing.
	key := ed25519.NewKeyFromSeed(make([]byte, 32))
	rec := record{Version: "promotion-result/v1", RequestID: r.ID(), Request: r.expected, Attempts: []Attempt{}}
	m := r.expected.mappings()
	rec.Completion.Mappings = m[:]
	rec.Completion.Readback = Readback{Observation{AttemptID{71, 1}, "reader", "2026-12-28T10:00:00Z", r.expected.Enrollment.Revision}, r.expected.Selection.Inventory}
	b := wire(rec)
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	s := Offline{Replay: x, Store: root, Key: key.Public().(ed25519.PublicKey), Completion: SignedRecord{b, ed25519.Sign(key, b)}, Inspect: func() (Authority, error) { return r.Authority(), nil }}
	return s
}

func TestOfflineResume(t *testing.T) {
	if os.Getenv("OPS33_REOPEN") == "1" {
		r, s, v := session(t)
		s.Completion = SignedRecord{}
		got, err := r.resume(t.Context(), s, v, func(string, bool) error { t.Fatal("unexpected repeat"); return refused })
		if err != nil || got.Mappings() != r.expected.mappings() {
			t.Fatal("reopen", err)
		}
		return
	}
	for _, after := range []bool{false, true} {
		for stop, role := range []string{"workload", "enrollment", "installer", "provenance", "completion"} {
			t.Run(fmt.Sprintf("%s-after-%t", role, after), func(t *testing.T) {
				dir := t.TempDir()
				t.Chdir(dir)
				r, s, v := session(t)
				counts := map[string]int{}
				hook := func(name string, done bool) error {
					if done {
						counts[name]++
					}
					if name == role && done == after {
						return errors.New("lost reply")
					}
					return nil
				}
				if got, err := r.resume(t.Context(), s, v, hook); err == nil || got.RequestID() != "" {
					t.Fatal("lost reply accepted")
				}
				want := stop
				if after {
					want++
				}
				files, err := os.ReadDir(".")
				if err != nil || len(files) != want {
					t.Fatal("effect count", files, err)
				}
				got, err := r.resume(t.Context(), s, v, func(name string, done bool) error {
					if done {
						counts[name]++
					}
					return nil
				})
				if err != nil || got.RequestID() != r.ID() || got.Mappings() != r.expected.mappings() || len(counts) != 5 {
					t.Fatal("retry", err, counts)
				}
				for _, n := range counts {
					if n != 1 {
						t.Fatal("duplicate")
					}
				}
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestOfflineResume$")
				cmd.Env = []string{"OPS33_REOPEN=1", "HOME=" + dir}
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			})
		}
	}
}

func TestOfflineHolds(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	r, s, v := session(t)
	hold := func(s Offline, v authenticator) {
		t.Helper()
		if _, err := r.resume(context.Background(), s, v, func(string, bool) error { t.Fatal("unexpected write"); return nil }); err == nil {
			t.Fatal("accepted")
		}
	}
	for _, bad := range []func(*Authority){
		func(a *Authority) { a.Private[2] = false }, func(a *Authority) { a.IDs[1]++ }, func(a *Authority) { a.Grants = "admin" }, func(a *Authority) { a.Sources[0] = "moved" },
	} {
		changed := s
		changed.Inspect = func() (Authority, error) { a := r.Authority(); bad(&a); return a, nil }
		hold(changed, v)
	}
	hold(s, nil)
	changed := s
	changed.Replay.Objects[3].Layer = []byte("wrong")
	hold(changed, v)
	changed = s
	changed.Completion.Signature = nil
	hold(changed, v)
	calls := 0
	changed = s
	changed.Inspect = func() (Authority, error) {
		calls++
		if calls > 1 {
			return Authority{}, refused
		}
		return r.Authority(), nil
	}
	hold(changed, v)
	if _, err := r.resume(t.Context(), s, v, nil); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 5 {
		t.Fatal("store")
	}
	for _, f := range files {
		path := filepath.Join(dir, f.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if os.WriteFile(path, []byte("conflict"), 0600) != nil {
			t.Fatal("damage")
		}
		hold(s, v)
		if os.WriteFile(path, b, 0600) != nil {
			t.Fatal("restore")
		}
	}
	if _, err := r.resume(t.Context(), s, v, nil); err != nil {
		t.Fatal(err)
	}
}
