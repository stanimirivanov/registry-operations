package checkout

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"

	"github.com/stanimirivanov/registry-operations/internal/ociread"
)

// CopyBlob borrows data and options to push a blob with ORAS and compare its
// digest-addressed readback byte for byte. The caller supplies a trusted endpoint
// and transport options. A failed push or readback may leave the blob stored.
func CopyBlob(ctx context.Context, endpoint string, data []byte, options ...string) error {
	if len(data) > ociread.Limit {
		return fmt.Errorf("blob exceeds fixture budget")
	}
	d := descriptor("", data)
	ref := endpoint + "@" + d.Digest
	args := append([]string{"blob", "push"}, options...)
	args = append(args, "--size", fmt.Sprint(len(data)), ref, "-")
	push := exec.CommandContext(ctx, "oras", args...)
	push.Stdin = bytes.NewReader(data)
	if err := push.Run(); err != nil {
		return fmt.Errorf("push blob: %w", err)
	}
	args = append([]string{"blob", "fetch"}, options...)
	args = append(args, "--output", "-", ref)
	got, err := ociread.Command(ctx, exec.CommandContext(ctx, "oras", args...), len(data))
	if err != nil {
		return fmt.Errorf("read back blob: %w", err)
	}
	if !bytes.Equal(got, data) {
		return fmt.Errorf("blob readback differs")
	}
	return nil
}
