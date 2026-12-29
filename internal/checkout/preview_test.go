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

// Fixed independently from test_promotion.py, conftest.py, the checkout
// receipt and the producer encoding at 31ac40b.
const (
	fixturePackage   = "ghcr.io/stanimirivanov/perfeng-deploy"
	fixtureArgo      = fixturePackage + "/argo"
	fixtureReleases  = fixturePackage + "/releases"
	fixtureManifest  = "application/vnd.oci.image.manifest.v1+json"
	fixtureLayer     = "application/vnd.oci.image.layer.v1.tar+gzip"
	fixtureBundle    = "application/vnd.dev.sigstore.bundle.v0.3+json"
	fixtureInstaller = "sha256:ebf9d514baea58e4ff5f0d28ca627d3bedebc07a06bf9a751f78e6912ac4a518"
	fixtureProof     = "sha256:a07a17887b223f55ee3ba72cb8164bccaa64ed56c4338c19d3462843cee3d91e"
)

func TestReviewedCheckoutIdentity(t *testing.T) {
	if Installer != fixtureInstaller || Proof != fixtureProof || Package != fixturePackage {
		t.Fatal("checkout receipt or package changed")
	}
}

// Use literal wire keys so fixture construction cannot follow a production
// change to JSON field names.
func fixtureDescriptor(d Descriptor) string {
	return fmt.Sprintf(`{"mediaType":%q,"digest":%q,"size":%d}`, d.MediaType, d.Digest, d.Size)
}
func fixtureRoot(config, layer Descriptor) string {
	return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":%s,"layers":[%s]}`, fixtureManifest, fixtureDescriptor(config), fixtureDescriptor(layer))
}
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
				return put(fixtureManifest, fixtureRoot(config, layer))
			}
			cfg := put("application/vnd.oci.empty.v1+json", "{}")
			en := put(fixtureLayer, "enrollment")
			work := put(fixtureLayer, "workload")
			er, wr := root(cfg, en), root(cfg, work)
			installCfg := put("application/json", fmt.Sprintf(`{"enrollment":"%s/argo@%s","workload":"%s/argo@%s"}`, fixturePackage, er.Digest, fixturePackage, wr.Digest))
			installer := root(installCfg, put("application/octet-stream", "installer"))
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
			if len(p.Packages[fixtureArgo]) != 5 || len(p.Packages[fixtureReleases]) != 6 || p.Roots["workload"] != wr.Digest || p.Roots["enrollment"] != er.Digest || p.Roots["installer"] != installer.Digest {
				t.Fatal("wrong inventory")
			}
			again, err := preview(layout, proof, installer.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256(proof)))
			if err != nil || !reflect.DeepEqual(p, again) {
				t.Fatal("unstable preview")
			}
			checkProducerInventory(t, p, installer, installCfg, er, wr, cfg, en, work, put("application/octet-stream", "installer"), proof)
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
	want := map[string][]Descriptor{fixtureArgo: {shared, enrollment, workload, en, work}, fixtureReleases: {installer, config, layer, shared, bundle, ref}}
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
	bundle := Descriptor{fixtureBundle, fmt.Sprintf("sha256:%x", sha256.Sum256(proof)), len(proof)}
	raw := fmt.Sprintf("{\n  \"schemaVersion\": 2,\n  \"mediaType\": %q,\n  \"artifactType\": %q,\n  \"config\": %s,\n  \"layers\": [\n    %s\n  ],\n  \"subject\": %s\n}\n", fixtureManifest, bundle.MediaType, desc(shared, "  "), desc(bundle, "    "), desc(installer, "  "))
	ref := Descriptor{fixtureManifest, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))), len(raw)}
	return raw, bundle, ref
}
