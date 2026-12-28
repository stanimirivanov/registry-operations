package retained

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const limit = 4 << 20

var address = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func readCommand(ctx context.Context, n int, program string, args ...string) ([]byte, error) {
	if n < 0 || n > limit {
		return nil, errors.New("invalid OCI size")
	}
	cmd := exec.CommandContext(ctx, program, args...)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(output, int64(n)+1))
	if len(b) > n {
		err = errors.New("OCI object exceeds synthetic fixture budget")
	}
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

// Layouts names the two local package pairs used by the offline rehearsal.
type Layouts struct{ Source, Destination string }

func (s Layouts) path(retained bool, pkg string) string {
	base := s.Source
	if retained {
		base = s.Destination
	}
	return filepath.Join(base, pkg)
}
func oras(ctx context.Context, n int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	return readCommand(ctx, n, "oras", args...)
}
func read(ctx context.Context, path, kind, value string, size int) ([]byte, error) {
	if !address.MatchString(value) {
		return nil, errors.New("invalid digest")
	}
	b, err := oras(ctx, size, kind, "fetch", "--oci-layout", "--output", "-", path+"@"+value)
	if err != nil {
		return nil, err
	}
	if digest(b) != value {
		return nil, errors.New("wrong OCI bytes")
	}
	return b, nil
}
func copyRoot(ctx context.Context, src, dst, value, tag string) error {
	_, err := oras(ctx, limit, "cp", "--from-oci-layout", "--to-oci-layout", src+"@"+value, dst+":"+tag)
	return err
}
func resolve(ctx context.Context, path, tag string) (string, error) {
	b, err := oras(ctx, 256, "resolve", "--oci-layout", path+":"+tag)
	return strings.TrimSpace(string(b)), err
}
