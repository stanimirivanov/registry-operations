package promotion

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
	"github.com/stanimirivanov/deployment-primitives/provenance"
)

// Cosign borrows the Linux amd64 executable and an independently enrolled
// public trusted root. RootDigest must come from trusted policy outside the
// recording. Neither the bundle nor a returned receipt supplies trust.
type Cosign struct {
	Binary, Root []byte
	RootDigest   string
}

func (v Cosign) authenticate(ctx context.Context, descriptor, bundle []byte, builder, issuer string) error {
	if len(v.Root) == 0 || len(v.Root) > limit || hash(v.Root) != v.RootDigest || len(v.Binary) > 200<<20 || hash(v.Binary) != "sha256:46dbdcb5467a3dfec2526923d0b3365e40c8d9dc00ec23d5aca3437449e8cbfd" {
		return provenance.ErrUnavailable
	}
	dir, err := os.MkdirTemp("/tmp", "operations-proof-")
	if err != nil {
		return provenance.ErrUnavailable
	}
	defer os.RemoveAll(dir)
	var pins []*os.File
	for i, data := range [][]byte{v.Binary, v.Root, bundle, descriptor} {
		name := filepath.Join(dir, strconv.Itoa(i))
		mode := os.FileMode(0400)
		if i == 0 {
			mode = 0500
		}
		if os.WriteFile(name, data, mode) != nil {
			return provenance.ErrUnavailable
		}
		f, err := os.Open(name)
		if err != nil {
			return provenance.ErrUnavailable
		}
		defer f.Close()
		if os.Remove(name) != nil {
			return provenance.ErrUnavailable
		}
		pins = append(pins, f)
	}
	argv := []string{"cosign", "verify-blob-attestation", "--offline", "--new-bundle-format", "--type", "slsaprovenance1", "--trusted-root", "/proc/self/fd/3", "--bundle", "/proc/self/fd/4", "--certificate-identity", builder, "--certificate-oidc-issuer", issuer, "/proc/self/fd/5"}
	spec := process.Spec{Executable: pins[0], ExtraFiles: pins[1:], MaxStdout: 1 << 20, MaxStderr: 1 << 20, Timeout: 60 * time.Second, Cleanup: 2 * time.Second}
	if _, err := process.Run(ctx, spec.WithInvocation(argv, dir, []string{"HOME=" + dir}, nil)); err != nil {
		return provenance.ErrInvalid
	}
	return nil
}
