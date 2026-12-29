package checkout

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type inventoryWitness struct {
	*rehearsal
	calls int
}

func (w *inventoryWitness) catalog(context.Context, string) (inventory, error) {
	w.calls++
	return inventory{}, fmt.Errorf("unexpected inventory")
}

func TestManifestWireNames(t *testing.T) {
	s, in := setup(t, stage)
	blobs := filepath.Join(in.layout, "blobs", "sha256")
	raw, err := os.ReadFile(filepath.Join(blobs, in.installer[7:]))
	if err != nil {
		t.Fatal(err)
	}
	var original struct {
		Config json.RawMessage
		Layers []json.RawMessage
	}
	if err = json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	original.Config = bytes.Replace(original.Config, []byte("{"), []byte(`{"annotations":{"DIGEST":"extension"},`), 1)
	empty := Descriptor{"application/vnd.oci.empty.v1+json", fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("{}"))), 2}
	// Rebind the synthetic receipt to the exact input bytes. A digest mismatch
	// or an unrelated receipt refusal must not mask a field-selection error.
	selectBytes := func(doc string) selection {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(doc)))
		if err := os.WriteFile(filepath.Join(blobs, hash), []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
		candidate := in
		candidate.installer = "sha256:" + hash
		_, _, proof := producerProof(Descriptor{fixtureManifest, candidate.installer, len(doc)}, empty, in.bundle)
		candidate.manifest = proof.Digest
		return candidate
	}
	canonical := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"artifactType":"fixture","config":%s,"layers":[%s],"subject":%s,"annotations":{"CONFIG":"extension"}}`, fixtureManifest, original.Config, original.Layers[0], original.Config)
	exercise := func(t *testing.T, document string) {
		t.Helper()
		if !json.Valid([]byte(document)) {
			t.Fatal("invalid fixture")
		}
		candidate := selectBytes(document)
		if _, err := preview(candidate.layout, candidate.bundle, candidate.installer, candidate.proof); err == nil {
			t.Error("preview accepted ambiguous input")
		}
		witness := &inventoryWitness{rehearsal: s}
		if _, err := publish(t.Context(), candidate, witness, stage); err == nil || witness.calls != 0 || len(s.writes) != 0 {
			t.Fatalf("ambiguous input reached destination: %v, %d calls", err, witness.calls)
		}
	}
	t.Run("conflicting-config", func(t *testing.T) {
		exact := `"config":` + string(original.Config)
		other := `"Config":` + string(original.Layers[0])
		for _, pair := range []string{exact + "," + other, other + "," + exact} {
			exercise(t, strings.Replace(canonical, exact, pair, 1))
		}
	})
	for _, part := range []string{"manifest", "config", "layers", "subject"} {
		t.Run(part, func(t *testing.T) {
			var fields map[string]json.RawMessage
			object := canonical
			keys := []string{"schemaVersion", "mediaType", "artifactType", "config", "layers", "subject"}
			if part != "manifest" {
				object = string(original.Config)
				if part == "layers" {
					object = string(original.Layers[0])
				}
				keys = []string{"mediaType", "digest", "size"}
			}
			if err := json.Unmarshal([]byte(object), &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range keys {
				t.Run(key, func(t *testing.T) {
					exact := fmt.Sprintf("%q:%s", key, fields[key])
					alias := fmt.Sprintf("%q:%s", strings.ToUpper(key), fields[key])
					conflict := fmt.Sprintf("%q:null", strings.ToUpper(key))
					for _, variant := range []string{alias, alias + "," + exact, exact + "," + alias, exact + "," + exact, conflict + "," + exact, exact + "," + conflict} {
						changed := strings.Replace(object, exact, variant, 1)
						if changed == object {
							t.Fatal("missing test key")
						}
						if part != "manifest" {
							prefix := fmt.Sprintf("%q:", part)
							if part == "layers" {
								prefix += "["
							}
							changed = strings.Replace(canonical, prefix+object, prefix+changed, 1)
						}
						exercise(t, changed)
					}
				})
			}
		})
	}
	restored := selectBytes(canonical)
	plans, err := prepare(restored)
	if err != nil || !bytes.Equal(plans[1].objects[restored.installer], []byte(canonical)) {
		t.Fatal("canonical bytes changed", err)
	}
	if _, err = publish(t.Context(), restored, s, stage); err != nil {
		t.Fatal("restored copy", err)
	}
}
