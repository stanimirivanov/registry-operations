package checkout

import (
	"errors"

	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

// UnmarshalJSON keeps OCI field selection identical during preview, preparation
// and retained readback. It borrows raw, assigning m only on success. The original
// wire bytes remain the digest input.
func (m *Manifest) UnmarshalJSON(raw []byte) error {
	var fields strictjson.Fields
	if err := strictjson.Decode(raw, &fields); err != nil {
		return err
	}
	var decoded Manifest
	if !fields.Read("config", &decoded.Config) ||
		!fields.Read("layers", &decoded.Layers) ||
		!fields.Optional("schemaVersion", &decoded.Schema) ||
		!fields.Optional("mediaType", &decoded.MediaType) ||
		!fields.Optional("artifactType", &decoded.ArtifactType) ||
		!fields.Optional("subject", &decoded.Subject) {
		return errors.New("invalid OCI manifest fields")
	}
	*m = decoded
	return nil
}

// UnmarshalJSON reads digest, size and optional mediaType with exact key names.
// It ignores extensions, borrows raw for the call and assigns d only on success.
func (d *Descriptor) UnmarshalJSON(raw []byte) error {
	var fields strictjson.Fields
	if err := strictjson.Decode(raw, &fields); err != nil {
		return err
	}
	var decoded Descriptor
	if !fields.Read("digest", &decoded.Digest) ||
		!fields.Read("size", &decoded.Size) ||
		!fields.Optional("mediaType", &decoded.MediaType) {
		return errors.New("invalid OCI descriptor fields")
	}
	*d = decoded
	return nil
}
