package promotion

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
)

var (
	ErrCustody = errors.New("promotion custody unavailable or untrusted")
	ErrRecord  = errors.New("incomplete or conflicting promotion result")
)

type SignedRecord struct {
	Payload   []byte
	Signature []byte
}

// Lookup returns all records for one exact request. It must report missing
// or ambiguous custody, never search by tag or choose the latest attempt.
type Lookup func(requestID string) ([]SignedRecord, error)

type Mapping struct {
	Role     string `json:"role"`
	Source   string `json:"source"`
	Retained string `json:"retained"`
}

type record struct {
	Version    string    `json:"version"`
	RequestID  string    `json:"requestID"`
	Request    binding   `json:"request"`
	Attempts   []Attempt `json:"attempts"`
	Completion struct {
		Original *AttemptID `json:"original"`
		Readback Readback   `json:"readback"`
		Mappings []Mapping  `json:"mappings"`
	} `json:"completion"`
}

// V1 has one spelling and field order, allowing JSON whitespace. Round-trip
// the typed form to reject duplicate, omitted, case-folded and extra fields.
func (rec *record) decode(payload []byte) bool {
	if json.Unmarshal(payload, rec) != nil {
		return false
	}
	encoded, err := json.Marshal(rec)
	var compact bytes.Buffer
	return err == nil && json.Compact(&compact, payload) == nil && bytes.Equal(compact.Bytes(), encoded)
}

// Result contains evidence of a past readback. Only a successful Resolve
// supplies a request ID. The result carries no approval or current grant.
type Result struct {
	requestID string
	mappings  [4]Mapping
	attempts  []Attempt
	original  Observation
	readback  Readback
}

// Mappings returns the authenticated addresses in D, P, W, E order.
func (r Result) Mappings() [4]Mapping { return r.mappings }
func (r Result) RequestID() string    { return r.requestID }

func (b binding) mappings() [4]Mapping {
	e, s := b.Enrollment, b.Selection
	pair := func(role, digest string, source, retained repository) Mapping {
		return Mapping{role, source.Name + "@" + digest, retained.Name + "@" + digest}
	}
	return [4]Mapping{
		pair("installer", s.Descriptor, e.CandidateReleases, e.RetainedReleases),
		pair("provenance", s.Proof, e.CandidateReleases, e.RetainedReleases),
		pair("workload", s.Workload, e.CandidateArgo, e.RetainedArgo),
		pair("enrollment", s.Enrollment, e.CandidateArgo, e.RetainedArgo),
	}
}

// Resolve authenticates the exact bytes with a key supplied independently
// of the lookup. Neither candidates nor returned records choose this root.
func (r Request) Resolve(key ed25519.PublicKey, lookup Lookup) (Result, error) {
	if r.id == "" {
		return Result{}, ErrSelection
	}
	if lookup == nil || len(key) != ed25519.PublicKeySize {
		return Result{}, ErrCustody
	}
	trusted := bytes.Clone(key)
	records, err := lookup(r.id)
	if err != nil || len(records) != 1 {
		return Result{}, ErrCustody
	}
	// Bound the offline snapshot (including history) before copying it.
	// The complete four-role example fits in 5 KiB.
	if len(records[0].Payload) > 64<<10 {
		return Result{}, ErrRecord
	}
	payload := bytes.Clone(records[0].Payload)
	if !ed25519.Verify(trusted, payload, records[0].Signature) {
		return Result{}, ErrCustody
	}
	var got record
	if !got.decode(payload) || got.Version != "promotion-result/v1" ||
		got.RequestID != r.id || got.Request != r.expected || len(got.Completion.Mappings) != 4 {
		return Result{}, ErrRecord
	}
	// Exactly four entries and one match for each distinct role leave no
	// room for duplicates. Never collapse submitted entries into a map.
	result := Result{requestID: r.id, attempts: got.Attempts, readback: got.Completion.Readback}
	for i, want := range r.expected.mappings() {
		j := slices.Index(got.Completion.Mappings, want)
		if j < 0 {
			return Result{}, ErrRecord
		}
		result.mappings[i] = got.Completion.Mappings[j]
	}
	result.original, err = got.history(result.mappings)
	if err != nil {
		return Result{}, err
	}
	return result, nil
}
