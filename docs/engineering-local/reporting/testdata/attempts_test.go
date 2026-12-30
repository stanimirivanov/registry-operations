package promotion

import (
	"errors"
	"os"
	"slices"
	"testing"
)

// Observe attempts before publish, including any refused writes. This is
// the offline boundary used by TestOfflineResume, never a remote endpoint.
func TestH5Attempts(t *testing.T) {
	t.Chdir(t.TempDir())
	r, s, verify := session(t)
	var attempts []string
	ledger := func(role string, after bool) error {
		if !after {
			attempts = append(attempts, role)
		}
		return nil
	}
	lost := func(role string, after bool) error {
		if err := ledger(role, after); err != nil {
			return err
		}
		if role == "workload" && after {
			return errors.New("lost acknowledgement")
		}
		return nil
	}
	if res, err := r.resume(t.Context(), s, verify, lost); err == nil || res.RequestID() != "" || !slices.Equal(attempts, []string{"workload"}) {
		t.Fatal("interruption not observed")
	}
	if os.Getenv("H5_INJECT") == "1" {
		_ = ledger("workload", false)
	}
	outcome, err := r.resume(t.Context(), s, verify, ledger)
	if err != nil || outcome.RequestID() != r.ID() {
		t.Fatal("resume did not complete")
	}
	want := []string{"workload", "enrollment", "installer", "provenance", "completion"}
	if !slices.Equal(attempts, want) {
		t.Fatalf("unexpected attempt ledger %v", attempts)
	}
	s.Completion = SignedRecord{}
	outcome, err = r.resume(t.Context(), s, verify, ledger)
	if err != nil || outcome.RequestID() != r.ID() || !slices.Equal(attempts, want) {
		t.Fatal("completed replay attempted a write or failed")
	}
	t.Log("attempts including reopen", attempts)
}
