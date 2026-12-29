package checkout

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutReadLimit(t *testing.T) {
	s, _ := setup(t, stage)
	d := descriptor("text/plain", []byte("data"))
	path := filepath.Join(s.path(fixtureArgo), "blobs", "sha256", d.Digest[7:])
	for _, tc := range []struct {
		name, data string
		valid      bool
	}{
		{"exact", "data", true}, {"over", "datax", false}, {"short", "dat", false}, {"changed", "xxxx", false}, {"restored", "data", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			b, err := s.read(t.Context(), fixtureArgo, d)
			if tc.valid {
				if err != nil || !bytes.Equal(b, []byte("data")) {
					t.Fatal(err)
				}
			} else if err == nil || b != nil {
				t.Fatal("accepted damaged object")
			}
		})
	}
}
func TestSourceBounds(t *testing.T) {
	s, in := setup(t, stage)
	path := filepath.Join(in.layout, "blobs", "sha256", in.installer[7:])
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{raw[:len(raw)-1], bytes.Repeat([]byte("x"), len(raw)), make([]byte, (4<<20)+1)} {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := publish(t.Context(), in, s, stage); err == nil || len(s.writes) != 0 {
			t.Fatal("invalid source reached writer")
		}
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(in); err != nil {
		t.Fatal(err)
	}
}
