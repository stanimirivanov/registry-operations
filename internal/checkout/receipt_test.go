package checkout

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestEnrollmentRequest(t *testing.T) {
	b := []byte("reviewed proof")
	receipt := fmt.Sprintf("sha256:%x", sha256.Sum256(b))
	req, err := enrollmentRequest([]byte("other"), receipt)
	if err == nil || !strings.Contains(err.Error(), "Operations receipt") || req != nil {
		t.Fatal("unreviewed bundle produced a request")
	}
	req, err = enrollmentRequest(b, receipt)
	want := []string{"gh", "secret", "set", "PERFENG_CHECKOUT_PROOF_B64", "--repo", "stanimirivanov/registry-operations", "--env", "perfeng-public-promotion"}
	if err != nil || req == nil || !slices.Equal(req.args, want) || string(req.stdin) != "cmV2aWV3ZWQgcHJvb2Y=" {
		t.Fatal("wrong receipt request")
	}
}
