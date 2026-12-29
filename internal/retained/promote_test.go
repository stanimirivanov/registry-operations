package retained

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Reviewed destination from the qualification fixture, independent of the writer.
const reviewedDestination = "ghcr.io/stanimirivanov/registry-qualification-a-retained"

// Wire identities from the reviewed private qualification fixture at 31ac40b.
const (
	fixtureManifest = "application/vnd.oci.image.manifest.v1+json"
	fixtureBundle   = "application/vnd.dev.sigstore.bundle.v0.3+json"
	fixtureEmpty    = "application/vnd.oci.empty.v1+json"
	fixtureLayer    = "application/vnd.oci.image.layer.v1.tar+gzip"
)

// The selection test puts this binary on PATH as an ORAS invocation witness.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "oras" {
		if err := os.WriteFile(os.Getenv("RO40_ORAS_MARKER"), []byte("called"), 0600); err != nil {
			os.Exit(2)
		}
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestUnreviewedSelection(t *testing.T) {
	raw, err := os.ReadFile("../../projects/perfeng/src/perfeng_promotion/fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var receipt Receipt
	if err = json.Unmarshal(raw, &receipt); err != nil || len(receipt.Statement) == 0 || !address.MatchString(receipt.Descriptor) {
		t.Fatal("missing reviewed fixture", err)
	}
	selected := "sha256:" + strings.Repeat("2", 64)
	proof := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("synthetic proof manifest")))
	if selected == receipt.Descriptor {
		t.Fatal("fixture must differ from selected digest")
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(exe, filepath.Join(dir, "oras")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	marker := filepath.Join(dir, "called")
	t.Setenv("RO40_ORAS_MARKER", marker)
	_, err = Promote(t.Context(), Layouts{}, selected, proof, receipt, func([]byte, []byte) error { t.Fatal("unexpected verifier"); return nil })
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("ORAS invoked before selection refusal", statErr)
	}
	if err == nil || err.Error() != "select the reviewed synthetic descriptor" {
		t.Fatalf("expected early selection refusal: %v", err)
	}
	// Establish that an invocation really is observable in this environment.
	if err := exec.CommandContext(t.Context(), "oras", "version").Run(); err == nil {
		t.Fatal("unexpected witness success")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("ORAS witness unavailable", err)
	}
}

func TestRetainedLayouts(t *testing.T) {
	retainedCases(t, "")
	if layout, ok := os.LookupEnv("PERFENG_QUALIFICATION_LAYOUT"); ok {
		if layout == "" {
			t.Fatal("empty producer layout")
		}
		t.Run("producer", func(t *testing.T) { retainedCases(t, layout) })
	} else {
		t.Log("optional private producer layout absent")
	}
}
func retainedCases(t *testing.T, layout string) {
	for _, mode := range []string{"repeat", "proof-media", "manifest-fields", "invalid-utf8", "dsse", "subject", "materials", "signer", "missing-layer", "interruption-conflict", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s := Layouts{t.TempDir(), t.TempDir()}
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, base := range []string{s.Source, s.Destination} {
				for _, pkg := range []string{"argo", "releases"} {
					path := filepath.Join(base, pkg)
					if err := os.MkdirAll(filepath.Join(path, "blobs", "sha256"), 0700); err != nil {
						t.Fatal(err)
					}
					write(filepath.Join(path, "oci-layout"), []byte(`{"imageLayoutVersion":"1.0.0"}`))
					write(filepath.Join(path, "index.json"), []byte(`{"schemaVersion":2,"manifests":[]}`))
				}
			}
			type object map[string]any
			wire := func(v any) []byte {
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			value := func(d object) string { return d["digest"].(string) }
			indices := map[string][]object{}
			put := func(pkg, media string, b []byte) object {
				h := fmt.Sprintf("%x", sha256.Sum256(b))
				write(filepath.Join(s.Source, pkg, "blobs", "sha256", h), b)
				return object{"size": len(b), "mediaType": media, "digest": "sha256:" + h}
			}
			manifest := func(pkg string, m object) object {
				m["mediaType"] = fixtureManifest
				m["schemaVersion"] = 2
				d := put(pkg, fixtureManifest, wire(m))
				indices[pkg] = append(indices[pkg], d)
				write(filepath.Join(s.Source, pkg, "index.json"), wire(object{"schemaVersion": 2, "manifests": indices[pkg]}))
				return d
			}
			empty := func(pkg string) object { return put(pkg, fixtureEmpty, []byte("{}")) }
			refs := map[string]string{}
			for _, role := range []string{"enrollment", "workload"} {
				d := manifest("argo", object{"config": empty("argo"), "layers": []object{put("argo", fixtureLayer, []byte(role))}})
				refs[role] = reviewedDestination + "/argo@" + value(d)
			}
			installer := manifest("releases", object{"config": put("releases", "application/vnd.perfeng.release.config.v2+json", wire(refs)), "layers": []object{put("releases", fixtureLayer, []byte("installer"))}})
			selected := value(installer)
			stmt := wire(object{"subject": []object{{"name": reviewedDestination + "/releases", "digest": object{"sha256": selected[7:]}}}})
			if layout != "" {
				receipt := importProducer(t, layout, s, refs)
				selected = receipt.Descriptor
				stmt = receipt.Statement
				raw, err := os.ReadFile(filepath.Join(layout, "descriptor.json"))
				if err != nil || digest(raw) != selected {
					t.Fatal("producer descriptor differs from receipt")
				}
				installer = object{"mediaType": fixtureManifest, "digest": selected, "size": len(raw)}
				indices["releases"] = append(indices["releases"], installer)
			}
			payload := stmt
			if mode == "materials" {
				payload = []byte(`{"wrong":"materials"}`)
			}
			bundle := wire(object{"dsseEnvelope": object{"payloadType": "application/vnd.in-toto+json", "payload": base64.StdEncoding.EncodeToString(payload)}, "verificationMaterial": object{"tlogEntries": []object{{"inclusionProof": object{"checkpoint": object{"envelope": "test"}}}}}})
			layer := put("releases", fixtureBundle, bundle)
			subject := installer
			if mode == "subject" {
				subject = empty("releases")
			}
			proof := value(manifest("releases", object{"artifactType": fixtureBundle, "subject": subject, "config": empty("releases"), "layers": []object{layer}}))
			refs["installer"] = reviewedDestination + "/releases@" + selected
			refs["provenance"] = reviewedDestination + "/releases@" + proof
			r := Receipt{selected, stmt}
			installerBytes, err := os.ReadFile(filepath.Join(s.Source, "releases", "blobs", "sha256", selected[7:]))
			if err != nil {
				t.Fatal(err)
			}
			verify := func(document, signature []byte) error {
				if mode == "materials" || mode == "subject" {
					t.Fatal("unbound proof reached verifier")
				}
				if !bytes.Equal(document, installerBytes) || !bytes.Equal(signature, bundle) {
					t.Fatal("wrong verification input")
				}
				if mode == "signer" {
					return errors.New("untrusted signer")
				}
				return nil
			}
			run := func(cp copier) (map[string]string, error) { return promote(ctx, s, selected, proof, r, verify, cp) }
			tags := func(pkg string) []string {
				b, err := exec.Command("oras", "repo", "tags", "--oci-layout", filepath.Join(s.Destination, pkg)).Output()
				if err != nil {
					t.Fatal(err)
				}
				return strings.Fields(string(b))
			}
			switch mode {
			case "proof-media":
				for _, field := range []string{"manifest", "artifact", "subject", "config", "layer"} {
					t.Run(field, func(t *testing.T) {
						// Change only the selected media type while preserving all blob bytes.
						var changed object
						raw, err := os.ReadFile(filepath.Join(s.Source, "releases", "blobs", "sha256", proof[7:]))
						if err != nil {
							t.Fatal(err)
						}
						if err = json.Unmarshal(raw, &changed); err != nil {
							t.Fatal(err)
						}
						const other = "application/octet-stream"
						switch field {
						case "manifest":
							changed["mediaType"] = other
						case "artifact":
							changed["artifactType"] = other
						case "subject", "config":
							changed[field].(map[string]any)["mediaType"] = other
						case "layer":
							changed["layers"].([]any)[0].(map[string]any)["mediaType"] = other
						}
						bad := put("releases", fixtureManifest, wire(changed))
						roots := append(indices["releases"], bad)
						write(filepath.Join(s.Source, "releases", "index.json"), wire(object{"schemaVersion": 2, "manifests": roots}))
						_, err = promote(ctx, s, selected, value(bad), r,
							func([]byte, []byte) error { t.Fatal("unexpected verifier"); return nil },
							func(context.Context, string, string, string, string) error { t.Fatal("unexpected copy"); return nil })
						if err == nil || !strings.Contains(err.Error(), "proof does not bind") {
							t.Fatalf("expected proof binding refusal: %v", err)
						}
					})
				}
				got, err := run(copyRoot)
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("restored proof: %v", err)
				}
			case "manifest-fields":
				for _, key := range []string{"config", "digest"} {
					t.Run(key, func(t *testing.T) {
						field := []byte(fmt.Sprintf("%q:", key))
						alias := []byte(fmt.Sprintf("%q:null,%q:", strings.ToUpper(key), key))
						modified := bytes.Replace(installerBytes, field, alias, 1)
						if bytes.Equal(modified, installerBytes) {
							t.Fatal("missing installer field")
						}
						bad := put("releases", fixtureManifest, modified)
						roots := append(indices["releases"], bad)
						write(filepath.Join(s.Source, "releases", "index.json"), wire(object{"schemaVersion": 2, "manifests": roots}))
						receipt := r
						receipt.Descriptor = value(bad)
						_, err := promote(ctx, s, receipt.Descriptor, proof, receipt,
							func([]byte, []byte) error { t.Fatal("unexpected verifier"); return nil },
							func(context.Context, string, string, string, string) error { t.Fatal("unexpected copy"); return nil })
						if err == nil || err.Error() != "invalid OCI manifest fields" {
							t.Fatalf("expected manifest field refusal, got %v", err)
						}
					})
				}
				got, err := run(copyRoot)
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("restored installer: %v", err)
				}
			case "invalid-utf8":
				// Keep the signed payload valid. A lossy decoder could silently
				// replace this byte in an otherwise unrelated string.
				badBundle := bytes.Replace(bundle, []byte(`"test"`), []byte{'"', 0xff, '"'}, 1)
				if bytes.Equal(bundle, badBundle) {
					t.Fatal("missing fixture checkpoint")
				}
				badLayer := put("releases", fixtureBundle, badBundle)
				badProof := value(manifest("releases", object{"artifactType": fixtureBundle, "subject": installer, "config": empty("releases"), "layers": []object{badLayer}}))
				_, err := promote(ctx, s, selected, badProof, r, func([]byte, []byte) error { t.Fatal("malformed UTF-8 reached verifier"); return nil }, func(context.Context, string, string, string, string) error {
					t.Fatal("malformed UTF-8 reached copy")
					return nil
				})
				if err == nil || !strings.Contains(err.Error(), "UTF-8") || len(tags("argo"))+len(tags("releases")) != 0 {
					t.Fatal("expected UTF-8 refusal before writes", err)
				}
				got, err := run(copyRoot)
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("restored canonical proof: %v", err)
				}
			case "dsse":
				encoded := base64.StdEncoding.EncodeToString(stmt)
				canonical := fmt.Sprintf(`{"payload":%q,"payloadType":"application/vnd.in-toto+json"}`, encoded)
				for _, tc := range []struct{ name, key, alias, valid, wrong string }{
					{"envelope", "dsseEnvelope", "DSSEEnvelope", canonical, `{"payload":"e30=","payloadType":"application/vnd.in-toto+json"}`},
					{"payload", "payload", "Payload", fmt.Sprintf("%q", encoded), `"e30="`},
					{"type", "payloadType", "PayloadType", `"application/vnd.in-toto+json"`, `"other"`},
				} {
					t.Run(tc.name, func(t *testing.T) {
						field := fmt.Sprintf("%q:%s", tc.key, tc.valid)
						conflict := fmt.Sprintf("%q:%s", tc.alias, tc.wrong)
						for _, replacement := range []string{field + "," + conflict, conflict + "," + field, fmt.Sprintf("%q:%s", tc.alias, tc.valid), field + "," + field} {
							raw := strings.Replace(`{"dsseEnvelope":`+canonical+`}`, field, replacement, 1)
							if !json.Valid([]byte(raw)) {
								t.Fatal("invalid fixture")
							}
							badLayer := put("releases", fixtureBundle, []byte(raw))
							badProof := value(manifest("releases", object{"artifactType": fixtureBundle, "subject": installer, "config": empty("releases"), "layers": []object{badLayer}}))
							_, err := promote(ctx, s, selected, badProof, r, func([]byte, []byte) error { t.Fatal("ambiguous proof reached verifier"); return nil }, func(context.Context, string, string, string, string) error {
								t.Fatal("ambiguous proof reached copy")
								return nil
							})
							if err == nil || (!strings.Contains(err.Error(), "invalid DSSE envelope") && !strings.Contains(err.Error(), "duplicate JSON key")) {
								t.Fatalf("expected DSSE field refusal, got %v", err)
							}
						}
					})
				}
				if len(tags("argo"))+len(tags("releases")) != 0 {
					t.Fatal("refusal changed retained layouts")
				}
				got, err := run(copyRoot)
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("restored canonical proof: %v", err)
				}
			case "oversize":
				b, err := read(ctx, filepath.Join(s.Source, "releases"), "manifest", selected, 1)
				if b != nil || err == nil || !strings.Contains(err.Error(), "exceeds synthetic fixture budget") {
					t.Fatalf("budget result %v", err)
				}
			case "subject", "materials", "signer":
				_, err := run(copyRoot)
				reason := map[string]string{"subject": "proof does not bind", "materials": "wrong signed subject", "signer": "untrusted signer"}[mode]
				if err == nil || !strings.Contains(err.Error(), reason) || len(tags("argo"))+len(tags("releases")) != 0 {
					t.Fatalf("wrong refusal %v", err)
				}
			case "missing-layer":
				removed := false
				_, err := run(func(ctx context.Context, src, dst, d, tag string) error {
					if err := copyRoot(ctx, src, dst, d, tag); err != nil {
						return err
					}
					if strings.HasSuffix(tag, "-provenance") {
						if err := os.Remove(filepath.Join(dst, "blobs", "sha256", value(layer)[7:])); err != nil {
							t.Fatal(err)
						}
						removed = true
					}
					return nil
				})
				if !removed || err == nil {
					t.Fatal("lost proof layer must prevent success")
				}
			case "repeat", "interruption-conflict":
				checkRetained := retainedOracle(t, s, selected, refs)
				if mode == "interruption-conflict" {
					stop := errors.New("interrupted")
					_, err := run(func(ctx context.Context, src, dst, d, tag string) error {
						if strings.HasSuffix(tag, "-installer") {
							return stop
						}
						return copyRoot(ctx, src, dst, d, tag)
					})
					if !errors.Is(err, stop) || len(tags("argo")) != 2 || len(tags("releases")) != 0 {
						t.Fatalf("interrupted state %v", err)
					}
				}
				got, err := run(func(ctx context.Context, src, dst, d, tag string) error {
					if mode == "interruption-conflict" && dst == s.path(true, "argo") {
						t.Fatal("replayed accepted copy")
					}
					return copyRoot(ctx, src, dst, d, tag)
				})
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("wrong result %v %v", got, err)
				}
				checkRetained()
				got, err = run(func(context.Context, string, string, string, string) error { return errors.New("redundant copy") })
				if err != nil || !reflect.DeepEqual(got, refs) {
					t.Fatalf("retry %v", err)
				}
				checkRetained()
				if mode == "interruption-conflict" {
					tag := strings.ReplaceAll(selected, ":", "-") + "-provenance"
					if err := copyRoot(ctx, s.path(false, "releases"), s.path(true, "releases"), selected, tag); err != nil {
						t.Fatal(err)
					}
					_, err := run(copyRoot)
					if err == nil || !strings.Contains(err.Error(), "conflicts") {
						t.Fatalf("expected conflict: %v", err)
					}
					got, err := resolve(ctx, s.path(true, "releases"), tag)
					if err != nil || got != selected {
						t.Fatal("overwrote conflicting tag")
					}
				}
			}
		})
	}
}

func TestAmbiguousStatementRefused(t *testing.T) {
	if equalJSON([]byte(`{"subject":"other","subject":"approved"}`), []byte(`{"subject":"approved"}`)) {
		t.Fatal("duplicate key concealed an unreviewed subject")
	}
}

// importProducer uses only the supplied local layout and the reviewed receipt.
func importProducer(t *testing.T, layout string, s Layouts, refs map[string]string) Receipt {
	t.Helper()
	var r Receipt
	raw, err := os.ReadFile("../../projects/perfeng/src/perfeng_promotion/fixture.json")
	if err != nil || json.Unmarshal(raw, &r) != nil || !address.MatchString(r.Descriptor) {
		t.Fatal("invalid reviewed receipt")
	}
	if err := copyRoot(t.Context(), layout, s.path(false, "releases"), r.Descriptor, "source-installer"); err != nil {
		t.Fatal(err)
	}
	_, config, err := member(t.Context(), s.path(false, "releases"), r.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	var selected map[string]json.RawMessage
	if err = json.Unmarshal(config, &selected); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"enrollment", "workload"} {
		var ref string
		if err = json.Unmarshal(selected[role], &ref); err != nil {
			t.Fatal(err)
		}
		value, ok := strings.CutPrefix(ref, reviewedDestination+"/argo@")
		if !ok || !address.MatchString(value) {
			t.Fatal("invalid producer reference")
		}
		if err = copyRoot(t.Context(), layout, s.path(false, "argo"), value, "source-"+role); err != nil {
			t.Fatal(err)
		}
		refs[role] = ref
	}
	return r
}

// Capture the fixture bytes before promotion. Resolve destination tags without
// sharing the writer's naming or readback code.
func retainedOracle(t *testing.T, s Layouts, selected string, refs map[string]string) func() {
	t.Helper()
	type expectedRoot struct {
		path, tag, digest string
		objects           map[string][]byte
	}
	var expected []expectedRoot
	for role, pkg := range map[string]string{"enrollment": "argo", "workload": "argo", "installer": "releases", "provenance": "releases"} {
		_, value, ok := strings.Cut(refs[role], "@")
		if !ok {
			t.Fatal("missing fixture role", role)
		}
		tag := "sha256-" + strings.TrimPrefix(selected, "sha256:") + "-" + role
		item := expectedRoot{filepath.Join(s.Destination, pkg), tag, value, map[string][]byte{}}
		capture := func(d string) []byte {
			raw, err := os.ReadFile(filepath.Join(s.Source, pkg, "blobs", "sha256", strings.TrimPrefix(d, "sha256:")))
			if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != d {
				t.Fatal("invalid source object", role, d, err)
			}
			item.objects[d] = raw
			return raw
		}
		type child struct{ Digest string }
		var manifest struct {
			Config child
			Layers []child
		}
		if err := json.Unmarshal(capture(value), &manifest); err != nil {
			t.Fatal(err)
		}
		capture(manifest.Config.Digest)
		for _, layer := range manifest.Layers {
			capture(layer.Digest)
		}
		expected = append(expected, item)
	}
	return func() {
		t.Helper()
		for _, item := range expected {
			actual, err := exec.CommandContext(t.Context(), "oras", "resolve", "--oci-layout", item.path+":"+item.tag).Output()
			if err != nil || strings.TrimSpace(string(actual)) != item.digest {
				t.Fatalf("wrong retained binding for %s: got %q want %s (%v)", item.tag, actual, item.digest, err)
			}
			for d, want := range item.objects {
				got, err := os.ReadFile(filepath.Join(item.path, "blobs", "sha256", strings.TrimPrefix(d, "sha256:")))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("retained bytes differ for %s %s: %v", item.tag, d, err)
				}
			}
		}
	}
}
