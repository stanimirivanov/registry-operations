package checkout

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type writeAttempt struct{ pkg, tag string }

type rehearsal struct {
	layoutStore
	rows             map[string][]Version
	bindingsFixture  map[string][]Version
	expectedBindings map[string]map[string]string
	ids, visibility  map[string]string
	writes           []writeAttempt
	lose             bool
}

func (s *rehearsal) catalog(ctx context.Context, pkg string) (inventory, error) {
	roots, err := s.index(pkg)
	if err != nil {
		return inventory{}, err
	}
	return inventory{s.ids[pkg], s.visibility[pkg], append(slices.Clone(s.rows[pkg]), roots...)}, nil
}
func (s *rehearsal) bindings(ctx context.Context, pkg string) (map[string]string, error) {
	m, err := s.layoutStore.bindings(ctx, pkg)
	if err != nil {
		return nil, err
	}
	for _, row := range s.bindingsFixture[pkg] {
		for _, tag := range row.Tags {
			m[tag] = row.Digest
		}
	}
	return m, nil
}
func (s *rehearsal) push(ctx context.Context, pkg string, d Descriptor, b []byte, tag string) error {
	s.writes = append(s.writes, writeAttempt{pkg, tag})
	if err := s.layoutStore.push(ctx, pkg, d, b, tag); err != nil {
		return err
	}
	if s.lose && strings.HasSuffix(tag, "-workload") {
		return errors.New("lost acknowledgement")
	}
	return nil
}
func setup(t *testing.T, mode operation) (*rehearsal, selection) {
	t.Helper()
	return setupWithConfigs(t, mode, nil)
}

func setupWithConfigs(t *testing.T, mode operation, configs map[string]string) (*rehearsal, selection) {
	t.Helper()
	dir := t.TempDir()
	s := &rehearsal{layoutStore: layoutStore{dir: dir}, ids: map[string]string{fixtureArgo: "1", fixtureReleases: "2"}, visibility: map[string]string{fixtureArgo: "private", fixtureReleases: "private"}}
	if mode == appendPublic {
		s.rows = historical(t)
		s.bindingsFixture = historical(t)
		s.ids = map[string]string{fixtureArgo: "17786824", fixtureReleases: "17786830"}
		s.visibility = map[string]string{fixtureArgo: "public", fixtureReleases: "public"}
	}
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"argo", "releases", "source"} {
		base := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(base, "blobs", "sha256"), 0700); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(base, "oci-layout"), []byte(`{"imageLayoutVersion":"1.0.0"}`))
		write(filepath.Join(base, "index.json"), []byte(`{"schemaVersion":2,"manifests":[]}`))
	}
	source := filepath.Join(dir, "source")
	put := func(media string, b []byte) Descriptor {
		h := fmt.Sprintf("%x", sha256.Sum256(b))
		write(filepath.Join(source, "blobs", "sha256", h), b)
		return Descriptor{media, "sha256:" + h, len(b)}
	}
	root := func(cfg Descriptor, role string) Descriptor {
		media := fixtureLayer
		if role == "installer" {
			media = "application/octet-stream"
		}
		layer := put(media, []byte(role))
		return put(fixtureManifest, []byte(fixtureRoot(cfg, layer)))
	}
	empty := put("application/vnd.oci.empty.v1+json", []byte("{}"))
	argoRoot := func(role string) Descriptor {
		if config, ok := configs[role]; ok {
			return root(put("application/json", []byte(config)), role)
		}
		return root(empty, role)
	}
	en, work := argoRoot("enrollment"), argoRoot("workload")
	cfg := put("application/json", []byte(fmt.Sprintf(`{"enrollment":"%s@%s","workload":"%s@%s"}`, fixtureArgo, en.Digest, fixtureArgo, work.Digest)))
	installer := root(cfg, "installer")
	index, err := json.Marshal(struct {
		Schema int          `json:"schemaVersion"`
		Roots  []Descriptor `json:"manifests"`
	}{2, []Descriptor{en, work, installer}})
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(source, "index.json"), index)
	proof := []byte("synthetic recovered bundle")
	_, _, expected := producerProof(installer, empty, proof)
	// These values come from fixture construction and the independent producer
	// encoding, before any publisher code runs.
	prefix := "sha256-" + strings.TrimPrefix(installer.Digest, "sha256:") + "-"
	s.expectedBindings = map[string]map[string]string{
		"argo":     {prefix + "enrollment": en.Digest, prefix + "workload": work.Digest},
		"releases": {prefix + "installer": installer.Digest, prefix + "provenance": expected.Digest},
	}
	return s, selection{source, proof, installer.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256(proof)), expected.Digest, map[string]string{fixtureArgo: s.ids[fixtureArgo], fixtureReleases: s.ids[fixtureReleases]}}
}
func TestMissingHistoryStopsAllWrites(t *testing.T) {
	s, input := setup(t, appendPublic)
	for pkg, rows := range s.rows {
		for i := range rows {
			s.rows[pkg] = slices.Delete(slices.Clone(rows), i, i+1)
			_, err := publish(t.Context(), input, s, appendPublic)
			if err == nil || !strings.Contains(err.Error(), "prior release incomplete") || len(s.writes) != 0 {
				t.Fatalf("%s/%d: %v writes %v", pkg, i, err, s.writes)
			}
			s.rows[pkg] = rows
		}
	}
}

func TestAppendRecovery(t *testing.T) {
	s, in := setup(t, appendPublic)
	for _, damage := range []string{"wrong-id", "foreign-version", "changed-proof"} {
		t.Run(damage, func(t *testing.T) {
			original := s.ids[fixtureReleases]
			rows := s.rows[fixtureReleases]
			request := in
			switch damage {
			case "wrong-id":
				s.ids[fixtureReleases] = "999"
			case "foreign-version":
				s.rows[fixtureReleases] = append(rows, Version{"sha256:" + strings.Repeat("a", 64), []string{}})
			case "changed-proof":
				request.manifest = "sha256:" + strings.Repeat("b", 64)
			}
			_, err := publish(t.Context(), request, s, appendPublic)
			if err == nil || len(s.writes) != 0 {
				t.Fatalf("expected refusal before writes: %v", err)
			}
			s.ids[fixtureReleases] = original
			s.rows[fixtureReleases] = rows
		})
	}
	got, err := publish(t.Context(), in, s, appendPublic)
	priorBindings := historical(t)
	if historicalAttempt(s.writes, priorBindings) {
		t.Fatal("attempted historical tag during append")
	}
	if err != nil || len(got.Copied) != 4 {
		t.Fatalf("append: %+v %v", got, err)
	}
	checkAppendBindings(t, s)
	for pkg, prior := range historical(t) {
		index, err := s.index(pkg)
		if err != nil || len(index) != 2 {
			t.Fatalf("new roots: %v %v", index, err)
		}
		for _, row := range prior {
			for _, current := range index {
				if slices.Contains(current.Tags, row.Tags[0]) {
					t.Fatal("overwrote prior tag")
				}
			}
		}
	}
	beforeRetry := len(s.writes)
	if beforeRetry == 0 {
		t.Fatal("no append attempts recorded")
	}
	got, err = publish(t.Context(), in, s, appendPublic)
	if historicalAttempt(s.writes[beforeRetry:], priorBindings) {
		t.Fatal("attempted historical tag during retry")
	}
	if err != nil || len(got.Copied) != 0 || len(s.writes) != beforeRetry {
		t.Fatalf("retry: %+v %v", got, err)
	}
	checkAppendBindings(t, s)
}

func TestLostAcknowledgement(t *testing.T) {
	t.Run("synthetic", func(t *testing.T) { s, in := setup(t, stage); checkLostAcknowledgement(t, s, in) })
	layout, hasLayout := os.LookupEnv("PERFENG_PUBLIC_LAYOUT")
	proof, hasProof := os.LookupEnv("PERFENG_PUBLIC_PROOF")
	if !hasLayout && !hasProof {
		t.Log("optional public producer inputs absent")
		return
	}
	if !hasLayout || !hasProof {
		t.Fatal("public producer control requires layout and proof together")
	}
	t.Run("producer", func(t *testing.T) {
		s, in := setup(t, stage)
		in.layout = layout
		in.installer = fixtureInstaller
		in.proof = fixtureProof
		in.manifest = "sha256:63ae47b3bbace37a8214085bb4121cea013d6cde1bb8d63e3669f7634d29f759"
		b, err := readFile(proof, 4<<20)
		if err != nil {
			t.Fatal("cannot read supplied producer fixture")
		}
		in.bundle = b
		checkLostAcknowledgement(t, s, in)
	})
}
func checkLostAcknowledgement(t *testing.T, s *rehearsal, in selection) {
	s.lose = true
	_, err := publish(t.Context(), in, s, stage)
	if err == nil || !strings.Contains(err.Error(), "lost acknowledgement") || len(s.writes) != 6 || slices.ContainsFunc(s.writes, func(w writeAttempt) bool { return w.pkg != fixtureArgo }) {
		t.Fatalf("interruption: %v %v", err, s.writes)
	}
	for pkg, count := range map[string]int{fixtureArgo: 2, fixtureReleases: 0} {
		roots, err := s.index(pkg)
		if err != nil || len(roots) != count {
			t.Fatal("unexpected persisted state", roots, err)
		}
	}
	fresh := &rehearsal{layoutStore: s.layoutStore, ids: s.ids, visibility: s.visibility}
	got, err := publish(t.Context(), in, fresh, stage)
	if err != nil || len(got.Copied) != 2 || got.Packages[fixtureArgo] != 5 || got.Packages[fixtureReleases] != 6 || len(fresh.writes) != 6 || slices.ContainsFunc(fresh.writes, func(w writeAttempt) bool { return w.pkg != fixtureReleases }) {
		t.Fatalf("recovery: %+v %v %v", got, err, fresh.writes)
	}
	fresh.writes = nil
	for _, mode := range []operation{stage, verifyOnly} {
		got, err = publish(t.Context(), in, fresh, mode)
		if err != nil || len(got.Copied) != 0 || len(fresh.writes) != 0 {
			t.Fatalf("retry: %+v %v", got, err)
		}
	}
}

func TestStagingPreflight(t *testing.T) {
	for _, pkg := range []string{fixtureArgo, fixtureReleases} {
		for _, state := range []string{"absent", "public", "complete-public", "identity", "untagged"} {
			t.Run(filepath.Base(pkg)+"/"+state, func(t *testing.T) {
				s, in := setup(t, stage)
				reason := "staging requires a private package"
				switch state {
				case "absent":
					delete(s.ids, pkg)
					reason = "reviewed package missing or inaccessible"
				case "identity":
					s.ids[pkg] = "999"
					reason = "package identity changed"
				case "untagged":
					s.rows = map[string][]Version{pkg: {{"sha256:" + strings.Repeat("3", 64), []string{}}}}
					reason = "unexpected version"
				case "public":
					s.visibility[pkg] = "public"
				case "complete-public":
					ref, source := setup(t, stage)
					if _, err := publish(t.Context(), source, ref, stage); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(s.path(pkg), s.path(pkg)+"-empty"); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(ref.path(pkg), s.path(pkg)); err != nil {
						t.Fatal(err)
					}
					s.visibility[pkg] = "public"
				}
				if state == "absent" || state == "public" || state == "complete-public" {
					reason = pkg + ": " + reason
				}
				_, err := publish(t.Context(), in, s, stage)
				if err == nil || !strings.Contains(err.Error(), reason) || len(s.writes) != 0 {
					t.Fatalf("expected %q before first write, got %v %v", reason, err, s.writes)
				}
			})
		}
	}
}
func TestVerifyAndCorruption(t *testing.T) {
	s, in := setup(t, stage)
	t.Run("U23", func(t *testing.T) {
		if _, err := publish(t.Context(), in, s, verifyOnly); err == nil || !strings.Contains(err.Error(), "verification-only") || len(s.writes) != 0 {
			t.Fatal("incomplete verification", err)
		}
	})
	if _, err := publish(t.Context(), in, s, stage); err != nil {
		t.Fatal(err)
	}
	s.writes = nil
	t.Run("U24", func(t *testing.T) {
		s.visibility[fixtureArgo] = "public"
		got, err := publish(t.Context(), in, s, verifyOnly)
		wire, encodeErr := json.Marshal(got)
		if err != nil || encodeErr != nil || string(wire) != `{"status":"verified","copied":[],"packages":{"ghcr.io/stanimirivanov/perfeng-deploy/argo":5,"ghcr.io/stanimirivanov/perfeng-deploy/releases":6}}` || len(s.writes) != 0 {
			t.Fatal("verification during visibility change", got, err)
		}
	})
	t.Run("U25", func(t *testing.T) {
		s.visibility[fixtureArgo] = "private"
		path := filepath.Join(s.path(fixtureArgo), "blobs", "sha256", fmt.Sprintf("%x", sha256.Sum256([]byte("workload"))))
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("xxxxxxxx"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := publish(t.Context(), in, s, stage); err == nil || !strings.Contains(err.Error(), "wrong destination bytes") || len(s.writes) != 0 {
			t.Fatal("corrupt resume", err)
		}
	})
}

func TestMarkerRetirement(t *testing.T) {
	const pinned = "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b"
	s, in := setup(t, stage)
	for i, tags := range [][]string{{}, {"other"}, {"provisioning-marker", "extra"}} {
		t.Run(fmt.Sprintf("U%d", 28+i), func(t *testing.T) {
			s.rows = map[string][]Version{fixtureReleases: {{pinned, tags}}}
			if _, err := publish(t.Context(), in, s, stage); err == nil || !strings.Contains(err.Error(), "tag") || len(s.writes) != 0 {
				t.Fatalf("marker tags %v: %v", tags, err)
			}
		})
	}
	s.rows = nil
	if err := os.WriteFile(filepath.Join(s.dir, "marker.txt"), []byte("Operations disposable GHCR provisioning probe for issue 68.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{fixtureArgo, fixtureReleases} {
		cmd := exec.Command("oras", "push", "--oci-layout", "--artifact-type", "application/vnd.perfeng.provisioning-probe.v1", "--annotation", "org.opencontainers.image.created=2026-12-09T19:23:46Z", s.path(pkg)+":provisioning-marker", "marker.txt:text/plain")
		cmd.Dir = s.dir
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		bindings, err := s.bindings(t.Context(), pkg)
		if err != nil || bindings["provisioning-marker"] != pinned {
			t.Fatal("unexpected marker", bindings, err)
		}
	}
	got, err := publish(t.Context(), in, s, stage)
	if err != nil || got.Status != "retire-marker" || got.Packages[fixtureArgo] != 5 || got.Packages[fixtureReleases] != 6 {
		t.Fatal(got, err)
	}
	s.writes = nil
	want := got
	want.Copied = []string{}
	first, err := publish(t.Context(), in, s, stage)
	if err != nil || !reflect.DeepEqual(first, want) {
		t.Fatalf("marker retry changed receipt: %+v %v", first, err)
	}
	for i, pkg := range []string{fixtureArgo, fixtureReleases} {
		retry, err := publish(t.Context(), in, s, stage)
		if err != nil || retry.Status != "retire-marker" || len(retry.Copied) != 0 || len(retry.Retire) != 2-i {
			t.Fatal(retry, err)
		}
		if _, err := publish(t.Context(), in, s, verifyOnly); err == nil || !strings.Contains(err.Error(), "unexpected version") {
			t.Fatal("marker during verification", err)
		}
		receipt := retry.Retire[pkg]
		tags, err := s.bindings(t.Context(), pkg)
		if err != nil || receipt != got.Retire[pkg] || receipt.PackageID != in.ids[pkg] || receipt.MarkerDigest != pinned || receipt.CheckoutDigest == pinned || receipt.CheckoutDigest == "" || tags[receipt.CheckoutTag] != receipt.CheckoutDigest {
			t.Fatal("unexpected retirement receipt", receipt, err)
		}
		if err := exec.Command("oras", "manifest", "delete", "--force", "--oci-layout", s.path(pkg)+"@"+pinned).Run(); err != nil {
			t.Fatal(err)
		}
	}
	got, err = publish(t.Context(), in, s, verifyOnly)
	if err != nil || got.Status != "verified" || len(s.writes) != 0 {
		t.Fatal(got, err)
	}
}

func TestMissingResolvedHistory(t *testing.T) {
	s, in := setup(t, appendPublic)
	s.bindingsFixture[fixtureReleases] = s.bindingsFixture[fixtureReleases][:5]
	if _, err := publish(t.Context(), in, s, appendPublic); err == nil || !strings.Contains(err.Error(), "inventory disagree") || len(s.writes) != 0 {
		t.Fatal(err, s.writes)
	}
}

type changingHistory struct {
	*rehearsal
	reads int
}

func (s *changingHistory) catalog(ctx context.Context, pkg string) (inventory, error) {
	inv, err := s.rehearsal.catalog(ctx, pkg)
	if pkg == fixtureReleases {
		s.reads++
		if s.reads > 1 {
			inv.rows = inv.rows[1:]
		}
	}
	return inv, err
}
func TestHistoryChangesBeforeFirstWrite(t *testing.T) {
	s, in := setup(t, appendPublic)
	_, err := publish(t.Context(), in, &changingHistory{rehearsal: s}, appendPublic)
	if err == nil || !strings.Contains(err.Error(), "prior release incomplete") || len(s.writes) != 0 {
		t.Fatal(err, s.writes)
	}
}

func TestChangedProofBeforeStaging(t *testing.T) {
	s, in := setup(t, stage)
	in.manifest = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("another envelope")))
	if _, err := publish(t.Context(), in, s, stage); err == nil || !strings.Contains(err.Error(), "changed proof manifest") || len(s.writes) != 0 {
		t.Fatal(err, s.writes)
	}
}

func historicalAttempt(attempts []writeAttempt, prior map[string][]Version) bool {
	for _, w := range attempts {
		if w.tag == "" {
			continue
		}
		for _, row := range prior[w.pkg] {
			if slices.Contains(row.Tags, w.tag) {
				return true
			}
		}
	}
	return false
}

func TestHistoricalAttemptRecorded(t *testing.T) {
	s, _ := setup(t, appendPublic)
	prior := historical(t)
	for _, pkg := range []string{fixtureArgo, fixtureReleases} {
		tag := prior[pkg][0].Tags[0]
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := s.push(ctx, pkg, Descriptor{MediaType: fixtureManifest}, nil, tag)
		if err == nil || !slices.Equal(s.writes, []writeAttempt{{pkg, tag}}) || !historicalAttempt(s.writes, prior) {
			t.Fatal("failed historical push escaped observation", pkg)
		}
		roots, err := s.index(pkg)
		if err != nil || len(roots) != 0 {
			t.Fatal("canceled push changed layout", err)
		}
		s.writes = nil
	}
}

func checkAppendBindings(t *testing.T, s *rehearsal) {
	t.Helper()
	for pkg, bindings := range s.expectedBindings {
		for tag, want := range bindings {
			ref := filepath.Join(s.dir, pkg) + ":" + tag
			raw, err := exec.CommandContext(t.Context(), "oras", "resolve", "--oci-layout", ref).Output()
			if err != nil || strings.TrimSpace(string(raw)) != want {
				t.Fatalf("wrong append binding %s:%s: got %q want %s (%v)", pkg, tag, raw, want, err)
			}
		}
	}
}

func TestArgoConfigJSON(t *testing.T) {
	for _, role := range []string{"enrollment", "workload"} {
		t.Run(role, func(t *testing.T) {
			valid := map[string]string{role: `{"role":"` + role + `","settings":{"count":1}}`}
			destination, good := setupWithConfigs(t, stage, valid)
			if _, err := preview(good.layout, good.bundle, good.installer, good.proof); err != nil {
				t.Fatal("valid config refused", err)
			}
			for _, tc := range []struct{ name, config string }{
				{"malformed", `{"settings":`},
				{"duplicate", `{"settings":{"count":1,"count":2}}`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					// Rebuild every ancestor and the independent proof for the damaged
					// config so its bytes, size and digest still agree.
					_, bad := setupWithConfigs(t, stage, map[string]string{role: tc.config})
					if _, err := preview(bad.layout, bad.bundle, bad.installer, bad.proof); err == nil || !strings.Contains(err.Error(), "invalid checkout config") {
						t.Errorf("expected preview config refusal, got %v", err)
					}
					witness := &inventoryWitness{rehearsal: destination}
					if _, err := publish(t.Context(), bad, witness, stage); err == nil || !strings.Contains(err.Error(), "invalid checkout config") || witness.calls != 0 || len(destination.writes) != 0 {
						t.Fatalf("invalid config reached destination: %v, %d inventories, %d writes", err, witness.calls, len(destination.writes))
					}
				})
			}
			got, err := publish(t.Context(), good, destination, stage)
			if err != nil || len(got.Copied) != 4 {
				t.Fatalf("restored copy: %+v %v", got, err)
			}
			checkAppendBindings(t, destination)
		})
	}
}
