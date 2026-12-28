// Package ociread bounds rehearsal objects before returning any bytes.
package ociread

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

const Limit = 4 << 20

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

// Command requires a command created with the caller's context.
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
