package checkout

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/stanimirivanov/registry-operations/internal/ociread"
)

// layoutStore uses real OCI layouts for the offline copy and readback boundary.
type layoutStore struct {
	dir    string
	remote bool
}

func (s layoutStore) option() string {
	if s.remote {
		return "--plain-http"
	}
	return "--oci-layout"
}
func (s layoutStore) path(pkg string) string { return filepath.Join(s.dir, filepath.Base(pkg)) }
func (s layoutStore) index(pkg string) ([]Version, error) {
	b, err := readFile(filepath.Join(s.path(pkg), "index.json"), ociread.Limit)
	if err != nil {
		return nil, err
	}
	var index struct {
		Manifests []struct {
			Digest      string
			Annotations map[string]string
		}
	}
	if err = json.Unmarshal(b, &index); err != nil {
		return nil, err
	}
	tags := map[string][]string{}
	for _, d := range index.Manifests {
		if tags[d.Digest] == nil {
			tags[d.Digest] = []string{}
		}
		if tag := d.Annotations["org.opencontainers.image.ref.name"]; tag != "" {
			tags[d.Digest] = append(tags[d.Digest], tag)
		}
	}
	var rows []Version
	for digest, assigned := range tags {
		rows = append(rows, Version{digest, assigned})
	}
	return rows, nil
}
func (s layoutStore) bindings(ctx context.Context, pkg string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	path := s.path(pkg)
	b, err := ociread.Command(ctx, exec.CommandContext(ctx, "oras", "repo", "tags", s.option(), path), ociread.Limit)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, tag := range strings.Fields(string(b)) {
		raw, err := ociread.Command(ctx, exec.CommandContext(ctx, "oras", "resolve", s.option(), path+":"+tag), 256)
		if err != nil {
			return nil, err
		}
		result[tag] = strings.TrimSpace(string(raw))
	}
	return result, nil
}
func (s layoutStore) push(ctx context.Context, pkg string, d Descriptor, b []byte, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if tag == "" {
		return CopyBlob(ctx, s.path(pkg), b, s.option())
	}
	args := []string{"manifest", "push", s.option(), "--media-type", d.MediaType}
	if s.remote {
		args = append(args, "--distribution-spec", "v1.1-referrers-api")
	}
	args = append(args, s.path(pkg)+":"+tag, "-")
	cmd := exec.CommandContext(ctx, "oras", args...)
	cmd.Stdin = bytes.NewReader(b)
	return cmd.Run()
}
func readFile(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ociread.Read(f, n)
}
func (s layoutStore) read(ctx context.Context, pkg string, d Descriptor) ([]byte, error) {
	if !digestPattern.MatchString(d.Digest) {
		return nil, errors.New("invalid digest")
	}
	var raw []byte
	var err error
	if s.remote {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		kind := "blob"
		if d.MediaType == manifestType {
			kind = "manifest"
		}
		cmd := exec.CommandContext(ctx, "oras", kind, "fetch", s.option(), "--output", "-", s.path(pkg)+"@"+d.Digest)
		raw, err = ociread.Command(ctx, cmd, d.Size)
	} else {
		raw, err = readFile(filepath.Join(s.path(pkg), "blobs", "sha256", d.Digest[7:]), d.Size)
	}
	if err != nil {
		return nil, err
	}
	if descriptor("", raw).Digest != d.Digest {
		return nil, errors.New("wrong destination bytes")
	}
	return raw, nil
}
