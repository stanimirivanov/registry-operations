package promotion

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Public test evidence from perfeng-deploy 0be9263. No producer or signing key.
func TestOfflineCosign(t *testing.T) {
	path := os.Getenv("PERFENG_TEST_COSIGN")
	if path == "" {
		t.Log("installed verifier required in CI")
		return
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const dir = "testdata/installer/"
	blob := func(id string) []byte { return read(dir + "layout/blobs/sha256/" + id[7:]) }
	member := func(id string) Object {
		raw := blob(id)
		var m struct {
			Config struct{ Digest string }
			Layers []struct{ Digest string }
		}
		if json.Unmarshal(raw, &m) != nil || len(m.Layers) != 1 {
			t.Fatal("manifest")
		}
		return Object{raw, blob(m.Config.Digest), blob(m.Layers[0].Digest)}
	}
	d := member("sha256:8ff58be08a8630b4b597cda91ff03727f0817ad143f1204d7681a9c632cad46c")
	w := member("sha256:ee81427d876d9dc5d5323fd248e0d20a3d47725983563e5ae649762d180fbb7b")
	a := member("sha256:ce5e7a8cda845a373d5391502322ad9cd62becc3654e624892cddbfb3b0beabd")
	proof := read(dir + "provenance.json")
	if hash(proof) != "sha256:32f92ef598efd8653bc3cc96de2da9828ed814436b56d67e1c0a92ce858061dd" {
		t.Fatal("bundle")
	}
	var envelope struct{ DSSEEnvelope struct{ Payload string } }
	if json.Unmarshal(proof, &envelope) != nil {
		t.Fatal("proof")
	}
	stmt, err := base64.StdEncoding.DecodeString(envelope.DSSEEnvelope.Payload)
	if err != nil {
		t.Fatal(err)
	}
	fixture := wire(map[string]any{"descriptor": hash(d.Manifest), "statement": json.RawMessage(stmt)})
	e := offlineEnrollment()
	e.Fixture = hash(fixture)
	e.Issuer = "https://issuer.example"
	e.Builder = "builder@perfeng.invalid"
	e.RetainedArgo.Name = "ghcr.io/stanimirivanov/perfeng-deploy/argo"
	e.RetainedReleases.Name = "ghcr.io/stanimirivanov/perfeng-deploy/releases"
	v := Cosign{Binary: read(path), Root: read(dir + "trusted-root.json"), RootDigest: "sha256:3f90aa36f6cd59b0a2ea05312440e2283d13adcc2500b754626f28bed9992f94"}
	for _, fault := range []string{"", "identity", "issuer", "signature", "root", ""} {
		t.Run("verify-"+fault, func(t *testing.T) {
			policy, tool, bundle := e, v, proof
			switch fault {
			case "identity":
				policy.Builder = "wrong@perfeng.invalid"
			case "issuer":
				policy.Issuer = "https://other.invalid"
			case "root":
				tool.Root = []byte("{}")
			case "signature":
				var doc map[string]any
				if json.Unmarshal(proof, &doc) != nil {
					t.Fatal("bundle")
				}
				doc["dsseEnvelope"].(map[string]any)["signatures"].([]any)[0].(map[string]any)["sig"] = "Zm9yZ2Vk"
				bundle = wire(doc)
			}
			p := makeRoot([]byte("{}"), bundle, emptyType, bundleType, d.Manifest)
			objects := [4]Object{d, p, w, a}
			s := Selection{hash(d.Manifest), hash(p.Manifest), hash(w.Manifest), hash(a.Manifest), inventory(objects)}
			b := binding{policy, s}
			r := Request{b, hash(wire(b)), strings.Repeat("a", 40)}
			x := Replay{Fixture: fixture, Objects: objects, Earliest: time.Unix(1767225599, 0), Latest: time.Unix(1767225601, 0)}
			t.Chdir(t.TempDir())
			session := recording(t, r, x)
			session.Verifier = tool
			got, err := r.Resume(t.Context(), session)
			if err == nil && got.Mappings() != r.expected.mappings() {
				t.Fatal("mapping")
			}
			if err != nil {
				entries, _ := os.ReadDir(".")
				if len(entries) != 0 {
					t.Fatal("premature copy")
				}
			}
			if (err == nil) != (fault == "") {
				t.Fatal("proof decision", err)
			}
		})
	}
}
