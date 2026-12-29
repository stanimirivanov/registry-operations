package promotion

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/oci"
	"github.com/stanimirivanov/deployment-primitives/provenance"
)

func wire(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}

func makeRoot(config, layer []byte, media, kind string, subject []byte) Object {
	d := func(m string, b []byte) any { return map[string]any{"mediaType": m, "size": len(b), "digest": hash(b)} }
	m := map[string]any{"schemaVersion": 2, "mediaType": oci.Manifest, "config": d(media, config), "layers": []any{d(kind, layer)}}
	if subject != nil {
		m["subject"] = d(oci.Manifest, subject)
		m["artifactType"] = kind
	}
	return Object{wire(m), config, layer}
}
func sample() (Request, Replay, authenticator) {
	return sampleConfig("perfeng.release.v2", []string{"v1"})
}
func sampleConfig(format string, caps []string) (Request, Replay, authenticator) {
	e := offlineEnrollment()
	empty := []byte("{}")
	w := makeRoot(empty, []byte("W"), emptyType, tarType, nil)
	a := makeRoot(empty, []byte("E"), emptyType, tarType, nil)
	d := makeRoot(wire(map[string]any{"format": format, "targetCapabilities": caps, "workload": e.RetainedArgo.Name + "@" + hash(w.Manifest), "enrollment": e.RetainedArgo.Name + "@" + hash(a.Manifest)}), []byte("installer"), releaseType, tarType, nil)
	stmt := []byte(fmt.Sprintf(`{"subject":[{"digest":{"sha256":%q}}],"predicate":{"buildDefinition":{"resolvedDependencies":[{"uri":"https://github.com/stanimirivanov/perfeng-deploy.git","digest":{"gitCommit":"cf701902739661e490c2efe1b491f17b0e0cd1a5"}}]},"runDetails":{"builder":{"id":%q}}}}`, hash(d.Manifest)[7:], e.Builder))
	fixture := wire(map[string]any{"descriptor": hash(d.Manifest), "statement": json.RawMessage(stmt)})
	e.Fixture = hash(fixture)
	bundle := []byte(fmt.Sprintf(`{"dsseEnvelope":{"payloadType":"application/vnd.in-toto+json","payload":%q},"verificationMaterial":{"tlogEntries":[{"integratedTime":"100","inclusionProof":{"checkpoint":{"envelope":"test"}}}]}} `, base64.StdEncoding.EncodeToString(stmt)))
	p := makeRoot(empty, bundle, emptyType, bundleType, d.Manifest)
	objects := [4]Object{d, p, w, a}
	s := Selection{hash(d.Manifest), hash(p.Manifest), hash(w.Manifest), hash(a.Manifest), inventory(objects)}
	b := binding{e, s}
	r := Request{b, hash(wire(b)), "cf701902739661e490c2efe1b491f17b0e0cd1a5"}
	x := Replay{Fixture: fixture, Objects: objects, Earliest: time.Unix(99, 0), Latest: time.Unix(101, 0)}
	doc, proof := bytes.Clone(d.Manifest), bytes.Clone(bundle)
	return r, x, func(_ context.Context, m, p []byte, builder, issuer string) error {
		if !bytes.Equal(m, doc) || !bytes.Equal(p, proof) || issuer != e.Issuer || builder != e.Builder {
			return errors.New("private diagnostic")
		}
		return nil
	}
}

func TestRecordedGraph(t *testing.T) {
	r, x, v := sample()
	check := func(want bool) {
		t.Helper()
		err := r.verify(t.Context(), x, v)
		if (err == nil) != want || strings.Contains(fmt.Sprintf("%+v %#v", err, err), "private diagnostic") {
			t.Fatal("unexpected graph decision", err)
		}
	}
	check(true)
	for _, change := range []func(){
		func() { x.Objects[2].Layer = []byte("X") }, func() { x.Objects[1].Layer = nil }, func() { x.Objects[1].Layer = bytes.TrimSpace(x.Objects[1].Layer) },
		func() { x.Earliest = time.Unix(101, 0) }, func() { r.expected.Selection.Inventory = hash(nil) }, func() { r.expected.Selection.Proof = hash(nil) },
		func() { r.expected.Enrollment.Builder = "wrong" }, func() { r.expected.Enrollment.Issuer = "wrong" },
		func() { v = nil }, func() {
			v = func(context.Context, []byte, []byte, string, string) error {
				return fmt.Errorf("private diagnostic: %w", provenance.ErrUnavailable)
			}
		},
	} {
		change()
		check(false)
		r, x, v = sample()
		check(true)
	}
}

func TestReceiverConfig(t *testing.T) {
	for _, tc := range []struct {
		format string
		caps   []string
		ok     bool
	}{
		{"perfeng.release.v2", []string{"v1"}, true}, {"wrong", []string{"v1"}, false}, {"perfeng.release.v2", []string{""}, false}, {"perfeng.release.v2", nil, false}, {"perfeng.release.v2", []string{"v1"}, true},
	} {
		r, x, v := sampleConfig(tc.format, tc.caps)
		if (r.verify(t.Context(), x, v) == nil) != tc.ok {
			t.Fatal("release config")
		}
	}
}

func TestPrivateDiagnostics(t *testing.T) {
	const secret = "private.example/probe"
	x := Replay{Fixture: []byte(secret)}
	for _, value := range []any{Offline{Replay: x}, x, Object{Layer: x.Fixture}, Cosign{Root: x.Fixture}, Authority{Sources: [4]string{secret}}, struct{ Data Offline }{Offline{Replay: x}}} {
		for _, format := range []string{"%s", "%+v", "%#v", "%q", "%x"} {
			if !strings.Contains(fmt.Sprintf(format, value), "[private]") {
				t.Fatal("unmasked caller input", format)
			}
		}
	}
}
