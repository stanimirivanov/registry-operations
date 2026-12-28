package promotion_test

import (
	"errors"
	"testing"

	"github.com/stanimirivanov/registry-operations/internal/promotion"
)

const exampleID = "sha256:38ea94e15dd97b02a5a05a0d8f5a65e5cda23154230cadbc0e092559baf144b4"

func selected() promotion.Selection {
	return promotion.Selection{
		Descriptor: "sha256:0e12d0177a9f12771fdc702fafe5357c8fd1032c5859fbd45536bf7e942e0d43",
		Proof:      "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Workload:   "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		Enrollment: "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
		Inventory:  "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
	}
}

func TestPrivateRequestIdentity(t *testing.T) {
	input := selected()
	request, err := promotion.OfflinePerfeng(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Proof = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if request.ID() != exampleID {
		t.Fatalf("request ID = %q, want %q", request.ID(), exampleID)
	}
	second, err := promotion.OfflinePerfeng(input)
	if err != nil || second.ID() == request.ID() {
		t.Fatal("different P for the same D needs a new request")
	}
	key, record := control(t)
	result, err := second.Resolve(key, func(id string) ([]promotion.SignedRecord, error) {
		if id != second.ID() {
			t.Fatal("looked up the first request")
		}
		return []promotion.SignedRecord{record}, nil
	})
	if !errors.Is(err, promotion.ErrRecord) || result.RequestID() != "" {
		t.Fatal("old result accepted for a new proof")
	}
	checkControl(t)
}

func TestRefuseInvalidSelection(t *testing.T) {
	for name, change := range map[string]func(*promotion.Selection){
		"different descriptor": func(s *promotion.Selection) {
			s.Descriptor = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		},
		"tag instead of proof": func(s *promotion.Selection) { s.Proof = "latest" },
		"descriptor as proof":  func(s *promotion.Selection) { s.Proof = s.Descriptor },
		"missing workload":     func(s *promotion.Selection) { s.Workload = "" },
		"uppercase":            func(s *promotion.Selection) { s.Enrollment = "sha256:D" + s.Enrollment[8:] },
		"short inventory":      func(s *promotion.Selection) { s.Inventory = s.Inventory[:70] },
	} {
		t.Run(name, func(t *testing.T) {
			s := selected()
			change(&s)
			if r, err := promotion.OfflinePerfeng(s); err == nil || r.ID() != "" {
				t.Fatal("invalid selection produced a request")
			}
		})
	}
}
