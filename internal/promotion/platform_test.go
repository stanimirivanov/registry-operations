package promotion

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/oci"
)

// A multi-platform distribution is a receiver control only. The enrolled
// Perfeng roots must be individual manifests.
func TestSecondPlatform(t *testing.T) {
	type object map[string]any
	blobs := map[string][]byte{}
	put := func(media string, b []byte) object {
		d := hash(b)
		blobs[d] = b
		return object{"digest": d, "size": len(b), "mediaType": media}
	}
	encode := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var children []object
	for _, arch := range []string{"arm64", "amd64"} {
		m := put(oci.Manifest, encode(object{"schemaVersion": 2, "mediaType": oci.Manifest, "config": put("config", []byte("{}")), "layers": []object{put("layer", []byte(arch))}}))
		m["platform"] = object{"os": "linux", "architecture": arch}
		children = append(children, m)
	}
	index := encode(object{"schemaVersion": 2, "mediaType": oci.Index, "manifests": children})
	root := oci.Descriptor{MediaType: oci.Index, Size: int64(len(index)), Digest: hash(index)}
	blobs[root.Digest] = index
	open := func(_ context.Context, d oci.Descriptor) (io.ReadCloser, string, error) {
		return io.NopCloser(bytes.NewReader(blobs[d.Digest])), d.MediaType, nil
	}
	p := oci.Policy{Root: root, Platform: oci.Platform{OS: "linux", Architecture: "amd64"}, Configs: []string{"config"}, Layers: []string{"layer"}, Members: 7, MemberBytes: 2048, TotalBytes: 8192}
	for _, bad := range []bool{false, true, false} {
		if bad {
			blobs[hash([]byte("amd64"))] = []byte("arm64")
		} else {
			blobs[hash([]byte("amd64"))] = []byte("amd64")
		}
		inv, err := oci.VerifyGraph(t.Context(), open, root, p)
		if bad {
			if err == nil {
				t.Fatal("changed selected child")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var verified struct {
			Manifests []struct {
				Digest   string
				Platform oci.Platform
			}
		}
		if json.Unmarshal(blobs[inv.Root().Digest], &verified) != nil {
			t.Fatal("index")
		}
		var selected string
		for _, m := range verified.Manifests {
			if m.Platform == p.Platform {
				selected = m.Digest
			}
		}
		if selected != children[1]["digest"] {
			t.Fatal("wrong child", selected)
		}
	}
}
