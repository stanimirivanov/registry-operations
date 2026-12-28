package checkout

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"

	"github.com/stanimirivanov/registry-operations/internal/ociread"
)

// CopyBlob stages immutable content and verifies the returned bytes by digest.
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
