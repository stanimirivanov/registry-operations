// Package promotion resolves private Perfeng qualification evidence offline.
// It cannot approve, copy or install a release.
package promotion

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

var (
	digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	// ErrSelection indicates an invalid selection or uninitialized request.
	ErrSelection = errors.New("invalid private Perfeng selection")
)

// Selection is supplied independently of the result. Proof is the OCI
// manifest, not its bundle layer. Inventory identifies the expected graph.
type Selection struct {
	Descriptor string `json:"descriptor"`
	Proof      string `json:"proof"`
	Workload   string `json:"workload"`
	Enrollment string `json:"enrollment"`
	Inventory  string `json:"inventory"`
}

type repository struct {
	Name       string `json:"name"`
	ID         uint64 `json:"id"`
	Visibility string `json:"visibility"`
}

type enrollment struct {
	Version           string     `json:"version"`
	Revision          string     `json:"revision"`
	Project           string     `json:"project"`
	Channel           string     `json:"channel"`
	Publisher         string     `json:"publisher"`
	Builder           string     `json:"builder"`
	Issuer            string     `json:"issuer"`
	Fixture           string     `json:"fixture"`
	Policy            string     `json:"policy"`
	CandidateReleases repository `json:"candidateReleases"`
	CandidateArgo     repository `json:"candidateArgo"`
	RetainedReleases  repository `json:"retainedReleases"`
	RetainedArgo      repository `json:"retainedArgo"`
}

// All package IDs below are synthetic. Fixture pins the enrolled descriptor
// and full expected statement in projects/perfeng/src/perfeng_promotion/fixture.json.
func offlineEnrollment() enrollment {
	const candidate = "ghcr.io/stanimirivanov/registry-qualification-a"
	const retained = candidate + "-retained"
	return enrollment{
		Version:           "perfeng-private/v1",
		Revision:          "31ac40bbd52d35bd8d615217fddfb74730c31234",
		Project:           "perfeng",
		Channel:           "qualification",
		Publisher:         "stanimirivanov/perfeng-deploy",
		Builder:           "https://github.com/stanimirivanov/perfeng-deploy/.github/workflows/qualify-candidate.yml@refs/heads/main",
		Issuer:            "https://token.actions.githubusercontent.com",
		Fixture:           "sha256:4315ad53e499a905305679ec833c4dc9e42ad54ceec756a57fdd8737a24d56a1",
		Policy:            "perfeng-qualification/v1",
		CandidateReleases: repository{candidate + "/releases", 101, "private"},
		CandidateArgo:     repository{candidate + "/argo", 102, "private"},
		RetainedReleases:  repository{retained + "/releases", 201, "private"},
		RetainedArgo:      repository{retained + "/argo", 202, "private"},
	}
}

type binding struct {
	Enrollment enrollment `json:"enrollment"`
	Selection  Selection  `json:"selection"`
}

// Request holds the expected selection by value, independent of any attempt.
// It is safe for concurrent use. The zero value cannot resolve a result.
type Request struct {
	expected       binding
	id             string
	sourceRevision string
}

// OfflinePerfeng binds the independently selected digests to the reviewed route.
// Supply the enrolled descriptor and lowercase SHA-256 digests for every
// other field. An invalid selection returns ErrSelection. The caller must
// separately verify the graph, proof and inventory before trusting the bytes.
func OfflinePerfeng(s Selection) (Request, error) {
	const descriptor = "sha256:0e12d0177a9f12771fdc702fafe5357c8fd1032c5859fbd45536bf7e942e0d43"
	if s.Descriptor != descriptor || s.Proof == descriptor || !digest.MatchString(s.Proof) ||
		!digest.MatchString(s.Workload) || !digest.MatchString(s.Enrollment) || !digest.MatchString(s.Inventory) {
		return Request{}, ErrSelection
	}
	expected := binding{offlineEnrollment(), s}
	encoded, err := json.Marshal(expected)
	if err != nil {
		return Request{}, err
	}
	return Request{expected, fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), "cf701902739661e490c2efe1b491f17b0e0cd1a5"}, nil
}

// ID returns the exact custody lookup key, or "" for a zero Request.
func (r Request) ID() string { return r.id }
