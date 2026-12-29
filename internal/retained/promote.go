// Package retained rehearses private promotion and readback between local OCI layouts.
package retained

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/stanimirivanov/registry-operations/internal/checkout"
	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

const retainedPackage = "ghcr.io/stanimirivanov/registry-qualification-a-retained"
const manifestType = "application/vnd.oci.image.manifest.v1+json"
const bundleType = "application/vnd.dev.sigstore.bundle.v0.3+json"

// Receipt binds a reviewed installer digest to its expected signed statement.
// The caller owns the statement bytes and keeps them stable during promotion.
type Receipt struct {
	Descriptor string
	Statement  json.RawMessage
}

// Verify checks the borrowed installer and proof bytes without retaining or
// modifying them. A non-nil error stops promotion or retained readback.
type Verify func(document, bundle []byte) error
type root struct{ role, pkg, value string }

func desc(media string, b []byte) checkout.Descriptor {
	return checkout.Descriptor{MediaType: media, Digest: digest(b), Size: len(b)}
}
func child(ctx context.Context, path string, d checkout.Descriptor) ([]byte, error) {
	b, err := read(ctx, path, "blob", d.Digest, d.Size)
	if err == nil && len(b) != d.Size {
		return nil, errors.New("OCI child size mismatch")
	}
	return b, err
}
func member(ctx context.Context, path, value string) ([]byte, []byte, error) {
	raw, err := read(ctx, path, "manifest", value, limit)
	if err != nil {
		return nil, nil, err
	}
	var m checkout.Manifest
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, nil, err
	}
	if len(m.Layers) != 1 {
		return nil, nil, errors.New("expected one layer")
	}
	config, err := child(ctx, path, m.Config)
	if err != nil {
		return nil, nil, err
	}
	_, err = child(ctx, path, m.Layers[0])
	return raw, config, err
}
func equalJSON(a, b []byte) bool {
	var x, y any
	return strictjson.Decode(a, &x) == nil && strictjson.Decode(b, &y) == nil && reflect.DeepEqual(x, y)
}
func proofBinding(ctx context.Context, path, proof string, installer []byte, r Receipt, verify Verify) error {
	raw, err := read(ctx, path, "manifest", proof, limit)
	if err != nil {
		return err
	}
	var m checkout.Manifest
	if err = json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if len(m.Layers) != 1 {
		return errors.New("expected a single proof layer")
	}
	bundle, err := child(ctx, path, m.Layers[0])
	if err != nil {
		return err
	}
	subject := desc(manifestType, installer)
	want := checkout.Manifest{Schema: 2, MediaType: manifestType, ArtifactType: bundleType, Subject: &subject, Config: desc("application/vnd.oci.empty.v1+json", []byte("{}")), Layers: []checkout.Descriptor{desc(bundleType, bundle)}}
	expected, err := json.Marshal(want)
	if err != nil {
		return err
	}
	if !equalJSON(raw, expected) {
		return errors.New("proof does not bind selected descriptor and bundle")
	}
	if _, err = child(ctx, path, m.Config); err != nil {
		return err
	}
	var envelope, dsse strictjson.Fields
	if err = strictjson.Decode(bundle, &envelope); err != nil {
		return err
	}
	var payloadType, encoded string
	if !envelope.Read("dsseEnvelope", &dsse) || !dsse.Read("payloadType", &payloadType) || !dsse.Read("payload", &encoded) {
		return errors.New("invalid DSSE envelope")
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || strings.ContainsAny(encoded, "\r\n") || payloadType != "application/vnd.in-toto+json" || !equalJSON(payload, r.Statement) {
		return errors.New("wrong signed subject, builder, or release materials")
	}
	if verify == nil {
		return errors.New("missing proof verifier")
	}
	return verify(installer, bundle)
}
func graph(ctx context.Context, s Layouts, destination bool, r Receipt, proof string, v Verify) ([]root, error) {
	releases := s.path(destination, "releases")
	installer, config, err := member(ctx, releases, r.Descriptor)
	if err != nil {
		return nil, err
	}
	var refs map[string]json.RawMessage
	if err = strictjson.Decode(config, &refs); err != nil {
		return nil, err
	}
	var roots []root
	for _, role := range []string{"workload", "enrollment"} {
		var ref string
		if err = strictjson.Decode(refs[role], &ref); err != nil {
			return nil, err
		}
		value, ok := strings.CutPrefix(ref, retainedPackage+"/argo@")
		if !ok {
			return nil, errors.New("unexpected retained package")
		}
		if _, _, err = member(ctx, s.path(destination, "argo"), value); err != nil {
			return nil, err
		}
		roots = append(roots, root{role, "argo", value})
	}
	if err = proofBinding(ctx, releases, proof, installer, r, v); err != nil {
		return nil, err
	}
	return append(roots, root{"installer", "releases", r.Descriptor}, root{"provenance", "releases", proof}), nil
}

type copier func(context.Context, string, string, string, string) error

// Promote copies missing reviewed roots between local OCI layouts and returns
// caller-owned references after readback. An error may leave completed copies
// in the destination. Retrying the same selection rechecks existing bindings.
func Promote(ctx context.Context, s Layouts, selected, proof string, r Receipt, v Verify) (map[string]string, error) {
	return promote(ctx, s, selected, proof, r, v, copyRoot)
}
func promote(ctx context.Context, s Layouts, selected, proof string, r Receipt, v Verify, cp copier) (map[string]string, error) {
	if !address.MatchString(selected) || selected != r.Descriptor {
		return nil, errors.New("select the reviewed synthetic descriptor")
	}
	if !address.MatchString(proof) {
		return nil, errors.New("invalid proof address")
	}
	roles, err := graph(ctx, s, false, r, proof, v)
	if err != nil {
		return nil, err
	}
	tag := func(role string) string { return strings.ReplaceAll(selected, ":", "-") + "-" + role }
	var pending []root
	for _, r := range roles {
		path := s.path(true, r.pkg)
		tags, err := oras(ctx, limit, "repo", "tags", "--oci-layout", path)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(strings.Fields(string(tags)), tag(r.role)) {
			pending = append(pending, r)
			continue
		}
		value, err := resolve(ctx, path, tag(r.role))
		if err != nil {
			return nil, err
		}
		if value != r.value {
			return nil, fmt.Errorf("existing retained tag conflicts: %s", r.role)
		}
	}
	for _, r := range pending {
		if err := cp(ctx, s.path(false, r.pkg), s.path(true, r.pkg), r.value, tag(r.role)); err != nil {
			return nil, err
		}
	}
	refs := map[string]string{}
	for _, r := range roles {
		value, err := resolve(ctx, s.path(true, r.pkg), tag(r.role))
		if err != nil {
			return nil, err
		}
		if value != r.value {
			return nil, errors.New("retained tag readback failed")
		}
		refs[r.role] = retainedPackage + "/" + r.pkg + "@" + value
	}
	if _, err = graph(ctx, s, true, r, proof, v); err != nil {
		return nil, err
	}
	return refs, nil
}
