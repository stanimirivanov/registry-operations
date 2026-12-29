// Package ociread bounds rehearsal objects before returning any bytes.
package ociread

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

// Limit is the maximum byte budget for one rehearsal object.
const Limit = 4 << 20

// Read borrows r and returns caller-owned bytes through EOF, up to n bytes.
// It may consume one extra byte to detect overflow. Invalid budgets, read
// failures and overflow return nil bytes. The caller retains responsibility for closing r.
func Read(r io.Reader, n int) ([]byte, error) {
	if n < 0 || n > Limit {
		return nil, errors.New("invalid OCI size")
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(n)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > n {
		return nil, errors.New("OCI object exceeds synthetic fixture budget")
	}
	return b, nil
}

// Command takes an unstarted command constructed with ctx and captures at most
// n bytes of stdout. It waits for the direct child after a successful start,
// killing it on read failure or overflow. Cancellation depends on the command.
// Success returns caller-owned bytes. Errors return no partial output. The caller
// must discard cmd after the call.
func Command(ctx context.Context, cmd *exec.Cmd, n int) ([]byte, error) {
	if n < 0 || n > Limit {
		return nil, errors.New("invalid OCI size")
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	b, err := Read(output, n)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	status := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if status != nil {
		return nil, status
	}
	return b, nil
}
