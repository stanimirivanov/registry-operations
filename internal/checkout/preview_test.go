package checkout

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestPreviewInventory(t *testing.T) {
	for _, damage := range []string{"", "installer config", "enrollment layer", "workload layer"} {
		name := "checkout " + damage
		if damage == "" {
			name = "valid"
		}
		t.Run(name, func(t *testing.T) {
			layout := t.TempDir()
			dir := filepath.Join(layout, "blobs", "sha256")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			put := func(media, raw string) Descriptor {
				digest := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
				if err := os.WriteFile(filepath.Join(dir, digest), []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				return Descriptor{media, "sha256:" + digest, len(raw)}
			}
			root := func(config, layer Descriptor) Descriptor {
				c, _ := json.Marshal(config)
				l, _ := json.Marshal(layer)
				return put(manifestType, fmt.Sprintf(`{"schemaVersion":2,"config":%s,"layers":[%s]}`, c, l))
			}
			cfg := put("application/vnd.oci.empty.v1+json", "{}")
			en := put("text/plain", "enrollment")
			work := put("text/plain", "workload")
			er, wr := root(cfg, en), root(cfg, work)
			installCfg := put("application/json", fmt.Sprintf(`{"enrollment":"%s/argo@%s","workload":"%s/argo@%s"}`, Package, er.Digest, Package, wr.Digest))
			installer := root(installCfg, put("text/plain", "installer"))
			extra := root(cfg, put("text/plain", "outside disclosure"))
			if damage != "" {
				d := map[string]Descriptor{"installer config": installCfg, "enrollment layer": en, "workload layer": work}[damage]
				p := filepath.Join(dir, d.Digest[7:])
				var err error
				if damage == "enrollment layer" {
					err = os.Remove(p)
				} else {
					err = os.WriteFile(p, []byte(strings.Repeat("x", d.Size)), 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			proof := []byte("synthetic recovered bundle")
			p, err := preview(layout, proof, installer.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256(proof)))
			if damage != "" {
				if err == nil {
					t.Fatal("accepted damaged checkout")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Packages[Package+"/argo"]) != 5 || len(p.Packages[Package+"/releases"]) != 6 || p.Roots["workload"] != wr.Digest || p.Roots["enrollment"] != er.Digest || p.Roots["installer"] != installer.Digest {
				t.Fatal("wrong inventory")
			}
			again, err := preview(layout, proof, installer.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256(proof)))
			if err != nil || !reflect.DeepEqual(p, again) {
				t.Fatal("unstable preview")
			}
			checkProducerInventory(t, p, installer, installCfg, er, wr, cfg, en, work, put("text/plain", "installer"), proof)
			wire, _ := json.Marshal(p)
			if strings.Contains(string(wire), extra.Digest) || strings.Contains(string(wire), string(proof)) {
				t.Fatal("unreviewed disclosure")
			}
		})
	}
}

func checkProducerInventory(t *testing.T, p Preview, installer, config, enrollment, workload, shared, en, work, layer Descriptor, proof []byte) {
	t.Helper()
	raw, bundle, ref := producerProof(installer, shared, proof)
	got, err := json.MarshalIndent(p.ProofManifest, "", "  ")
	if err != nil || string(got)+"\n" != raw || p.Roots["provenance"] != ref.Digest {
		t.Fatal("producer manifest mismatch")
	}
	want := map[string][]Descriptor{Package + "/argo": {shared, enrollment, workload, en, work}, Package + "/releases": {installer, config, layer, shared, bundle, ref}}
	if len(p.Roots) != 4 || len(p.Packages) != len(want) {
		t.Fatal("unexpected package")
	}
	for pkg, items := range want {
		for _, item := range items {
			if !slices.Contains(p.Packages[pkg], item) {
				t.Fatalf("missing %s from %s", item.Digest, pkg)
			}
		}
	}
}
func producerProof(installer, shared Descriptor, proof []byte) (string, Descriptor, Descriptor) {
	// Independent producer key order and jq indentation, including the terminal LF.
	desc := func(d Descriptor, indent string) string {
		return fmt.Sprintf("{\n%s  \"mediaType\": %q,\n%s  \"digest\": %q,\n%s  \"size\": %d\n%s}", indent, d.MediaType, indent, d.Digest, indent, d.Size, indent)
	}
	bundle := Descriptor{"application/vnd.dev.sigstore.bundle.v0.3+json", fmt.Sprintf("sha256:%x", sha256.Sum256(proof)), len(proof)}
	raw := fmt.Sprintf("{\n  \"schemaVersion\": 2,\n  \"mediaType\": %q,\n  \"artifactType\": %q,\n  \"config\": %s,\n  \"layers\": [\n    %s\n  ],\n  \"subject\": %s\n}\n", "application/vnd.oci.image.manifest.v1+json", bundle.MediaType, desc(shared, "  "), desc(bundle, "    "), desc(installer, "  "))
	ref := Descriptor{"application/vnd.oci.image.manifest.v1+json", fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))), len(raw)}
	return raw, bundle, ref
}
