package reporting_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Ask the pinned tool for a reason independently of the product's public
// error. Only public offline fixtures are used. A setup error earns no credit.
func TestProof(t *testing.T) {
	const (
		fixture    = "../../../../../internal/promotion/testdata/installer/"
		descriptor = "8ff58be08a8630b4b597cda91ff03727f0817ad143f1204d7681a9c632cad46c"
		signer     = "builder@perfeng.invalid"
		issuer     = "https://issuer.example"
	)
	dir := t.TempDir()
	stage := func(from, name, want string, mode os.FileMode) string {
		t.Helper()
		data, err := os.ReadFile(from)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			t.Fatalf("blocked: missing or changed %s", name)
		}
		dest := filepath.Join(dir, name)
		if err := os.WriteFile(dest, data, mode); err != nil {
			t.Fatal(err)
		}
		return dest
	}
	bin := stage(os.Getenv("PERFENG_TEST_COSIGN"), "cosign", "46dbdcb5467a3dfec2526923d0b3365e40c8d9dc00ec23d5aca3437449e8cbfd", 0500)
	root := stage(fixture+"trusted-root.json", "root", "3f90aa36f6cd59b0a2ea05312440e2283d13adcc2500b754626f28bed9992f94", 0400)
	blob := stage(fixture+"layout/blobs/sha256/"+descriptor, "descriptor", descriptor, 0400)
	bundle := stage(fixture+"provenance.json", "proof", "32f92ef598efd8653bc3cc96de2da9828ed814436b56d67e1c0a92ce858061dd", 0400)
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	// The digest above binds the exact shape used by TestOfflineCosign.
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	envelope, _ := doc["dsseEnvelope"].(map[string]any)
	signatures, _ := envelope["signatures"].([]any)
	if len(signatures) != 1 {
		t.Fatal("expected one fixture signature")
	}
	signature, ok := signatures[0].(map[string]any)
	if !ok || signature["sig"] == nil {
		t.Fatal("expected signed fixture")
	}
	signature["sig"] = "Zm9yZ2Vk"
	changed, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	altered := filepath.Join(dir, "changed")
	if err := os.WriteFile(altered, changed, 0400); err != nil {
		t.Fatal(err)
	}
	t.Logf("changed bundle %x", sha256.Sum256(changed))
	for _, tc := range []struct {
		name, proof, identity, authority string
		exit                             int
		reason                           string
	}{
		{"original", bundle, signer, issuer, 0, "Verified OK"},
		{"identity", bundle, "wrong@perfeng.invalid", issuer, 1, `expected SAN value "wrong@perfeng.invalid", got "builder@perfeng.invalid"`},
		{"issuer", bundle, signer, "https://other.invalid", 1, `expected issuer value "https://other.invalid", got "https://issuer.example"`},
		{"signature", altered, signer, issuer, 1, "transparency log signature does not match"},
		{"restored", bundle, signer, issuer, 0, "Verified OK"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "verify-blob-attestation", "--offline", "--new-bundle-format", "--type", "slsaprovenance1", "--trusted-root", root, "--bundle", tc.proof, "--certificate-identity", tc.identity, "--certificate-oidc-issuer", tc.authority, blob)
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + dir}
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit || (err == nil) != (tc.exit == 0) || !strings.Contains(string(out), tc.reason) {
				t.Fatalf("want exit %d and %q, got %v without matching evidence", tc.exit, tc.reason, err)
			}
		})
	}
}
