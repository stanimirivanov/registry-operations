package promotion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/stanimirivanov/deployment-primitives/oci"
	"github.com/stanimirivanov/deployment-primitives/provenance"
	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

const (
	emptyType   = "application/vnd.oci.empty.v1+json"
	releaseType = "application/vnd.perfeng.release.config.v2+json"
	tarType     = "application/vnd.oci.image.layer.v1.tar+gzip"
	bundleType  = "application/vnd.dev.sigstore.bundle.v0.3+json"
	limit       = 4 << 20
)

var refused = errors.New("private promotion evidence refused")

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// Object contains the three exact recorded responses for a single role.
type Object struct{ Manifest, Config, Layer []byte }

// Replay borrows immutable D, P, W, E responses and independent time bounds.
// Fixture is the complete reviewed enrollment file, never a candidate claim.
type Replay struct {
	Objects          [4]Object
	Fixture          []byte
	Earliest, Latest time.Time
}

// Hash the compact JSON array of triples in D P W E order. The manifest
// commits to representation types and sizes, including repeated configs.
func inventory(objects [4]Object) string {
	var rows [4][3]string
	for i, o := range objects {
		rows[i] = [3]string{hash(o.Manifest), hash(o.Config), hash(o.Layer)}
	}
	b, _ := json.Marshal(rows)
	return hash(b)
}

func (o Object) graph(ctx context.Context, id, config, layer string, subject oci.Inventory) (oci.Inventory, error) {
	root := oci.Descriptor{Digest: id, Size: int64(len(o.Manifest)), MediaType: oci.Manifest}
	policy := oci.Policy{Root: root, Configs: []string{config}, Layers: []string{layer}, Members: 3, MemberBytes: limit, TotalBytes: 3 * limit, Subject: subject}
	if layer == bundleType {
		policy.ArtifactType = bundleType
	}
	if config == emptyType && !bytes.Equal(o.Config, []byte("{}")) {
		return oci.Inventory{}, refused
	}
	open := func(_ context.Context, d oci.Descriptor) (io.ReadCloser, string, error) {
		var b []byte
		switch d.MediaType {
		case oci.Manifest:
			b = o.Manifest
		case config:
			b = o.Config
		case layer:
			b = o.Layer
		default:
			return nil, "", refused
		}
		return io.NopCloser(bytes.NewReader(b)), d.MediaType, nil
	}
	return oci.VerifyGraph(ctx, open, root, policy)
}

type authenticator func(context.Context, []byte, []byte, string, string) error

func (r Request) verify(ctx context.Context, x Replay, authenticate authenticator) error {
	e, s := r.expected.Enrollment, r.expected.Selection
	if r.id == "" || authenticate == nil || len(x.Fixture) > limit || hash(x.Fixture) != e.Fixture || s.Workload == s.Enrollment {
		return refused
	}
	for _, o := range x.Objects {
		if len(o.Manifest) > limit || len(o.Config) > limit || len(o.Layer) > limit || len(o.Layer) == 0 {
			return refused
		}
	}
	d := x.Objects[0]
	inv, err := d.graph(ctx, s.Descriptor, releaseType, tarType, oci.Inventory{})
	if err != nil {
		return refused
	}
	var cfg strictjson.Fields
	var w, a, format string
	var caps []string
	if strictjson.Decode(d.Config, &cfg) != nil || len(cfg) != 4 || !cfg.Read("format", &format) || format != "perfeng.release.v2" || !cfg.Read("targetCapabilities", &caps) ||
		!cfg.Read("workload", &w) || !cfg.Read("enrollment", &a) || w != e.RetainedArgo.Name+"@"+s.Workload || a != e.RetainedArgo.Name+"@"+s.Enrollment {
		return refused
	}
	for _, capability := range caps {
		if capability == "" {
			return refused
		}
	}
	for i, id := range []string{s.Workload, s.Enrollment} {
		if _, err := x.Objects[i+2].graph(ctx, id, emptyType, tarType, oci.Inventory{}); err != nil {
			return refused
		}
	}
	p := x.Objects[1]
	if _, err := p.graph(ctx, s.Proof, emptyType, bundleType, inv); err != nil || inventory(x.Objects) != s.Inventory {
		return refused
	}
	expected := provenance.Expected{Inventory: inv, Repository: e.Publisher, Revision: r.sourceRevision, Builder: e.Builder, Earliest: x.Earliest, Latest: x.Latest}
	_, err = provenance.VerifySubject(ctx, p.Layer, expected, func(ctx context.Context, b []byte) (provenance.Facts, error) {
		if err := authenticate(ctx, bytes.Clone(d.Manifest), bytes.Clone(b), e.Builder, e.Issuer); err != nil {
			return provenance.Facts{}, err
		}
		return facts(b, x.Fixture, s.Descriptor)
	})
	return err
}

// Only parse claims after authentication. The pinned fixture also binds
// target, subject name, build type and every material in the statement.
func facts(bundle, fixture []byte, descriptor string) (provenance.Facts, error) {
	var zero provenance.Facts
	var doc, dsse, material, inclusion, checkpoint strictjson.Fields
	var entries []strictjson.Fields
	var kind, encoded, stamp, proof string
	if strictjson.Decode(bundle, &doc) != nil || !doc.Read("dsseEnvelope", &dsse) || !dsse.Read("payloadType", &kind) || kind != "application/vnd.in-toto+json" || !dsse.Read("payload", &encoded) ||
		!doc.Read("verificationMaterial", &material) || !material.Read("tlogEntries", &entries) || len(entries) != 1 || !entries[0].Read("integratedTime", &stamp) || !entries[0].Read("inclusionProof", &inclusion) || !inclusion.Read("checkpoint", &checkpoint) || !checkpoint.Read("envelope", &proof) || proof == "" {
		return zero, refused
	}
	sec, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || sec <= 0 || sec > 253402300799 {
		return zero, refused
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || strings.ContainsAny(encoded, "\r\n") {
		return zero, refused
	}
	var enrolled struct {
		Descriptor string
		Statement  any
	}
	var got any
	if strictjson.Decode(fixture, &enrolled) != nil || enrolled.Descriptor != descriptor || strictjson.Decode(payload, &got) != nil || !reflect.DeepEqual(got, enrolled.Statement) {
		return zero, refused
	}
	var stmt struct {
		Subject   []struct{ Digest struct{ SHA256 string } }
		Predicate struct {
			BuildDefinition struct {
				ResolvedDependencies []struct {
					URI    string
					Digest struct{ GitCommit string }
				}
			}
			RunDetails struct{ Builder struct{ ID string } }
		}
	}
	if json.Unmarshal(payload, &stmt) != nil || len(stmt.Subject) != 1 || len(stmt.Predicate.BuildDefinition.ResolvedDependencies) == 0 {
		return zero, refused
	}
	var result provenance.Facts
	for _, src := range stmt.Predicate.BuildDefinition.ResolvedDependencies {
		if src.URI != "https://github.com/stanimirivanov/perfeng-deploy.git" {
			continue
		}
		if result.Repository != "" {
			return zero, refused
		}
		result = provenance.Facts{Digest: "sha256:" + stmt.Subject[0].Digest.SHA256, Repository: "stanimirivanov/perfeng-deploy", Revision: src.Digest.GitCommit, Builder: stmt.Predicate.RunDetails.Builder.ID, Issued: time.Unix(sec, 0)}
	}
	return result, nil
}
