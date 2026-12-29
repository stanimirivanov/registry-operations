package checkout

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRegistryBlobReadback(t *testing.T) {
	port, err := strconv.ParseUint(os.Getenv("PERFENG_TEST_REGISTRY_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("missing disposable loopback registry port")
	}
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := CopyBlob(ctx, "127.0.0.1:"+strconv.Itoa(int(port))+"/ro40/test", []byte("independent loopback fixture"), "--plain-http"); err != nil {
		t.Fatal(err)
	}
}

type loopback struct{ layoutStore }

func (s loopback) catalog(ctx context.Context, pkg string) (inventory, error) {
	tags, err := s.bindings(ctx, pkg)
	if err != nil {
		return inventory{}, err
	}
	inv := inventory{id: map[string]string{fixtureArgo: "1", fixtureReleases: "2"}[pkg], visibility: "private"}
	for tag, digest := range tags {
		inv.rows = append(inv.rows, Version{digest, []string{tag}})
	}
	return inv, nil
}
func TestRegistryReferrer(t *testing.T) {
	port, err := strconv.ParseUint(os.Getenv("PERFENG_TEST_REGISTRY_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("missing disposable loopback registry port")
	}
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	_, in := setup(t, stage)
	s := loopback{layoutStore{dir: fmt.Sprintf("127.0.0.1:%d/test-%d", port, time.Now().UnixNano()), remote: true}}
	// Seed one current root in each package directly from the independent source layout.
	raw, err := os.ReadFile(filepath.Join(in.layout, "blobs", "sha256", in.installer[7:]))
	if err != nil {
		t.Fatal(err)
	}
	var installer Manifest
	if err = json.Unmarshal(raw, &installer); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(in.layout, "blobs", "sha256", installer.Config.Digest[7:]))
	if err != nil {
		t.Fatal(err)
	}
	var refs map[string]string
	if err = json.Unmarshal(config, &refs); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ pkg, role, digest string }{{fixtureArgo, "enrollment", strings.TrimPrefix(refs["enrollment"], fixtureArgo+"@")}, {fixtureReleases, "installer", in.installer}} {
		tag := strings.ReplaceAll(in.installer, ":", "-") + "-" + item.role
		cmd := exec.CommandContext(ctx, "oras", "cp", "--from-oci-layout", "--to-plain-http", in.layout+"@"+item.digest, s.path(item.pkg)+":"+tag)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("seed %s: %v %s", item.role, err, out)
		}
	}
	got, err := publish(ctx, in, s, stage)
	if err != nil || len(got.Copied) != 2 || got.Packages[fixtureArgo] != 5 || got.Packages[fixtureReleases] != 6 {
		t.Fatalf("registry staging: %+v %v", got, err)
	}
	got, err = publish(ctx, in, s, stage)
	if err != nil || len(got.Copied) != 0 {
		t.Fatal("registry retry", got, err)
	}
	proof, err := exec.CommandContext(ctx, "oras", "manifest", "fetch", "--plain-http", "--output", "-", s.path(fixtureReleases)+"@"+in.manifest).Output()
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	want := Descriptor{fixtureManifest, in.installer, len(raw)}
	if err = json.Unmarshal(proof, &m); err != nil {
		t.Fatal(err)
	}
	if m.MediaType != fixtureManifest || m.ArtifactType != fixtureBundle || m.Config.MediaType != "application/vnd.oci.empty.v1+json" {
		t.Fatal("stored proof media types")
	}
	if m.Subject == nil || *m.Subject != want || len(m.Layers) != 1 ||
		m.Layers[0].MediaType != fixtureBundle || m.Layers[0].Digest != in.proof ||
		fmt.Sprintf("sha256:%x", sha256.Sum256(proof)) != in.manifest {
		t.Fatal("stored proof binding", err)
	}
}
