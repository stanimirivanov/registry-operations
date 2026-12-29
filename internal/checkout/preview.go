// Package checkout validates receipt-bound OCI graphs and rehearses checkout copies.
package checkout

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stanimirivanov/registry-operations/internal/ociread"
	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

const (
	// Installer is the reviewed checkout installer manifest digest.
	Installer = "sha256:ebf9d514baea58e4ff5f0d28ca627d3bedebc07a06bf9a751f78e6912ac4a518"
	// Proof is the digest of the raw bundle accepted by PreviewCheckout.
	Proof = "sha256:a07a17887b223f55ee3ba72cb8164bccaa64ed56c4338c19d3462843cee3d91e"
	// Package is the approved parent of the Argo and releases repositories.
	Package      = "ghcr.io/stanimirivanov/perfeng-deploy"
	manifestType = "application/vnd.oci.image.manifest.v1+json"
	bundleType   = "application/vnd.dev.sigstore.bundle.v0.3+json"
)

// Descriptor identifies an OCI object by media type, content digest and byte size.
// Its three fields omit optional OCI metadata. Preserve the source bytes for copying.
type Descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int    `json:"size"`
}

// Manifest describes a root and its config, layers and optional subject.
// The original bytes determine the digest, including any extension metadata.
type Manifest struct {
	Schema       int          `json:"schemaVersion"`
	MediaType    string       `json:"mediaType"`
	ArtifactType string       `json:"artifactType,omitempty"`
	Config       Descriptor   `json:"config"`
	Layers       []Descriptor `json:"layers"`
	Subject      *Descriptor  `json:"subject,omitempty"`
}

// Preview holds caller-owned inventories and proof metadata for one checkout.
// It excludes the raw proof bundle.
type Preview struct {
	Roots         map[string]string       `json:"roots"`
	Packages      map[string][]Descriptor `json:"packages"`
	ProofManifest Manifest                `json:"proofManifest"`
}

func descriptor(media string, b []byte) Descriptor {
	return Descriptor{media, fmt.Sprintf("sha256:%x", sha256.Sum256(b)), len(b)}
}
func members(root *os.Root, selected string, data map[string][]byte, config any) ([]Descriptor, error) {
	read := func(value string, limit int) ([]byte, error) {
		if !digestPattern.MatchString(value) {
			return nil, errors.New("invalid digest")
		}
		f, err := root.Open(filepath.Join("blobs", "sha256", value[7:]))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b, err := ociread.Read(f, limit)
		if err != nil {
			return nil, err
		}
		if descriptor("", b).Digest != value {
			return nil, errors.New("digest mismatch")
		}
		if data != nil {
			data[value] = b
		}
		return b, nil
	}
	b, err := read(selected, ociread.Limit)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if len(m.Layers) != 1 {
		return nil, errors.New("expected one layer")
	}
	list := []Descriptor{descriptor(manifestType, b), m.Config}
	list = append(list, m.Layers...)
	for i, d := range list[1:] {
		b, err = read(d.Digest, d.Size)
		if err != nil {
			return nil, err
		}
		if len(b) != d.Size {
			return nil, errors.New("size mismatch")
		}
		if i == 0 {
			if err := strictjson.Decode(b, config); err != nil {
				return nil, fmt.Errorf("invalid checkout config: %w", err)
			}
		}
	}
	return list, nil
}

// PreviewCheckout validates the fixed receipt and local graph without registry
// access. It borrows bundle for the call and returns an empty preview on error.
func PreviewCheckout(path string, bundle []byte) (Preview, error) {
	return preview(path, bundle, Installer, Proof)
}
func preview(path string, bundle []byte, installer, proof string) (Preview, error) {
	return collect(path, bundle, installer, proof, nil)
}

// The fixed three source roots each have one config and one layer. Keep at
// most nine bounded source objects for the lifetime of a prepared copy.
func collect(path string, bundle []byte, installer, proof string, data map[string][]byte) (Preview, error) {
	var p Preview
	if len(bundle) > ociread.Limit {
		return p, errors.New("proof bundle exceeds fixture budget")
	}
	layer := descriptor(bundleType, bundle)
	if layer.Digest != proof {
		return p, errors.New("proof bundle differs from the Operations receipt")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return p, err
	}
	defer root.Close()
	var refs map[string]json.RawMessage
	release, err := members(root, installer, data, &refs)
	if err != nil {
		return p, err
	}
	roots := map[string]string{"installer": installer}
	var argoMembers []Descriptor
	seen := map[string]bool{}
	for _, role := range []string{"enrollment", "workload"} {
		var ref string
		if err := strictjson.Decode(refs[role], &ref); err != nil {
			return p, err
		}
		value, ok := strings.CutPrefix(ref, Package+"/argo@")
		if !ok {
			return p, errors.New("unexpected checkout Argo package")
		}
		var config json.RawMessage
		items, err := members(root, value, data, &config)
		if err != nil {
			return p, err
		}
		roots[role] = value
		for _, d := range items {
			if !seen[d.Digest] {
				argoMembers = append(argoMembers, d)
				seen[d.Digest] = true
			}
		}
	}
	empty := descriptor("application/vnd.oci.empty.v1+json", []byte("{}"))
	m := Manifest{2, manifestType, bundleType, empty, []Descriptor{layer}, &release[0]}
	wire, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return p, err
	}
	d := descriptor(manifestType, append(wire, '\n'))
	roots["provenance"] = d.Digest
	return Preview{roots, map[string][]Descriptor{Package + "/argo": argoMembers, Package + "/releases": append(release, empty, layer, d)}, m}, nil
}
