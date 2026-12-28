package checkout

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const markerDigest = "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b"
const markerTag = "provisioning-marker"

type operation int

const (
	stage operation = iota
	verifyOnly
	appendPublic
)

type selection struct {
	layout                     string
	bundle                     []byte
	installer, proof, manifest string
	ids                        map[string]string
}
type inventory struct {
	id, visibility string
	rows           []Version
}
type store interface {
	catalog(context.Context, string) (inventory, error)
	bindings(context.Context, string) (map[string]string, error)
	push(context.Context, string, Descriptor, []byte, string) error
	read(context.Context, string, Descriptor) ([]byte, error)
}
type retirement struct {
	PackageID      string `json:"packageId"`
	MarkerDigest   string `json:"markerDigest"`
	CheckoutTag    string `json:"checkoutTag"`
	CheckoutDigest string `json:"checkoutDigest"`
}
type result struct {
	Retire   map[string]retirement `json:"retire,omitempty"`
	Status   string                `json:"status"`
	Copied   []string              `json:"copied"`
	Packages map[string]int        `json:"packages"`
}
type root struct {
	tag     string
	members []Descriptor
}
type plan struct {
	pkg, id string
	roots   []root
	objects map[string][]byte
}

func prepare(in selection) ([]plan, error) {
	p, err := preview(in.layout, in.bundle, in.installer, in.proof)
	if err != nil {
		return nil, err
	}
	if p.Roots["provenance"] != in.manifest {
		return nil, errors.New("changed proof manifest")
	}
	wire, err := json.MarshalIndent(p.ProofManifest, "", "  ")
	if err != nil {
		return nil, err
	}
	data := map[string][]byte{in.manifest: append(wire, '\n'), in.proof: in.bundle, p.ProofManifest.Config.Digest: []byte("{}")}
	source, err := os.OpenRoot(in.layout)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	var plans []plan
	for _, pkg := range []string{argo, releases} {
		if len(in.ids) != 2 || in.ids[pkg] == "" {
			return nil, errors.New("wrong destination selection")
		}
		dst := plan{pkg: pkg, id: in.ids[pkg], objects: data}
		for _, d := range p.Packages[pkg] {
			if _, ok := data[d.Digest]; !ok {
				b, err := source.ReadFile(filepath.Join("blobs", "sha256", d.Digest[7:]))
				if err != nil {
					return nil, err
				}
				data[d.Digest] = b
			}
			if descriptor(d.MediaType, data[d.Digest]) != d {
				return nil, errors.New("wrong source bytes")
			}
		}
		roles := []string{"enrollment", "workload"}
		if pkg == releases {
			roles = []string{"installer", "provenance"}
		}
		for _, role := range roles {
			value := p.Roots[role]
			b := data[value]
			var m Manifest
			if err := json.Unmarshal(b, &m); err != nil {
				return nil, err
			}
			tag := strings.ReplaceAll(in.installer, ":", "-") + "-" + role
			dst.roots = append(dst.roots, root{tag, []Descriptor{m.Config, m.Layers[0], descriptor(manifestType, b)}})
		}
		plans = append(plans, dst)
	}
	return plans, nil
}
func (p plan) inspect(ctx context.Context, s store, mode operation) (map[string]string, error) {
	inv, err := s.catalog(ctx, p.pkg)
	if err != nil {
		return nil, err
	}
	if inv.id == "" {
		return nil, fmt.Errorf("%s: reviewed package missing or inaccessible", p.pkg)
	}
	if inv.id != p.id {
		return nil, errors.New("package identity changed")
	}
	allowed := map[string]string{}
	switch mode {
	case appendPublic:
		if inv.visibility != "public" || inv.id != map[string]string{argo: "17786824", releases: "17786830"}[p.pkg] {
			return nil, errors.New("wrong public package")
		}
		allowed = history(p.pkg)
	case stage:
		allowed[markerDigest] = markerTag
		if inv.visibility != "private" {
			return nil, fmt.Errorf("%s: staging requires a private package", p.pkg)
		}
	case verifyOnly:
		if inv.visibility != "private" && inv.visibility != "public" {
			return nil, errors.New("unknown package visibility")
		}
	default:
		return nil, errors.New("unknown operation")
	}
	for _, r := range p.roots {
		d := r.members[2].Digest
		if _, exists := allowed[d]; exists {
			return nil, errors.New("release collides with existing root")
		}
		allowed[d] = r.tag
	}
	if err := ValidateVersions(inv.rows, allowed); err != nil {
		return nil, err
	}
	if mode == appendPublic {
		if err := checkHistory(p.pkg, inv.rows); err != nil {
			return nil, err
		}
	}
	tags := map[string]string{}
	present := map[string]bool{}
	for _, row := range inv.rows {
		present[row.Digest] = true
		if len(row.Tags) == 1 {
			tags[row.Tags[0]] = row.Digest
		}
	}
	if present[markerDigest] {
		if tags[markerTag] != markerDigest {
			return nil, errors.New("marker must retain its provisioning tag")
		}
		raw, err := s.read(ctx, p.pkg, Descriptor{MediaType: manifestType, Digest: markerDigest, Size: 4096})
		if err != nil {
			return nil, err
		}
		if len(raw) > 4096 || descriptor(manifestType, raw).Digest != markerDigest {
			return nil, errors.New("wrong provisioning marker")
		}
	}
	actual, err := s.bindings(ctx, p.pkg)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(tags, actual) {
		return nil, errors.New("registry and package tag inventory disagree")
	}
	for _, r := range p.roots {
		if !present[r.members[2].Digest] {
			continue
		}
		for _, d := range r.members {
			b, err := s.read(ctx, p.pkg, d)
			if err != nil {
				return nil, err
			}
			if !bytes.Equal(b, p.objects[d.Digest]) {
				return nil, errors.New("wrong destination bytes")
			}
		}
	}
	return tags, nil
}
func publish(ctx context.Context, in selection, s store, mode operation) (result, error) {
	plans, err := prepare(in)
	if err != nil {
		return result{}, err
	}
	out := result{Retire: map[string]retirement{}, Status: "verified", Copied: []string{}, Packages: map[string]int{}}
	for _, p := range plans {
		if _, err = p.inspect(ctx, s, mode); err != nil {
			return result{}, err
		}
	}
	for _, p := range plans {
		tags, err := p.inspect(ctx, s, mode)
		if err != nil {
			return result{}, err
		}
		unique := map[string]bool{}
		for _, r := range p.roots {
			for _, d := range r.members {
				unique[d.Digest] = true
			}
			if tags[r.tag] == r.members[2].Digest {
				continue
			}
			if mode == verifyOnly {
				return result{}, errors.New("incomplete verification-only package")
			}
			for i, d := range r.members {
				tag := ""
				if i == 2 {
					tag = r.tag
				}
				// A second package can lose history after initial preflight.
				if mode == appendPublic {
					for _, destination := range plans {
						current, err := destination.inspect(ctx, s, mode)
						if err != nil {
							return result{}, err
						}
						if destination.pkg == p.pkg && current[r.tag] != "" {
							return result{}, errors.New("destination changed during append")
						}
					}
				}
				if err = s.push(ctx, p.pkg, d, p.objects[d.Digest], tag); err != nil {
					return result{}, err
				}
			}
			out.Copied = append(out.Copied, r.members[2].Digest)
		}
		out.Packages[p.pkg] = len(unique)
	}
	for _, p := range plans {
		tags, err := p.inspect(ctx, s, mode)
		if err != nil {
			return result{}, err
		}
		if tags[markerTag] == markerDigest {
			r := p.roots[0]
			out.Status = "retire-marker"
			out.Retire[p.pkg] = retirement{p.id, markerDigest, r.tag, r.members[2].Digest}
		}
		for _, r := range p.roots {
			if tags[r.tag] != r.members[2].Digest {
				return result{}, errors.New("incomplete destination version inventory")
			}
		}
	}

	return out, nil
}
