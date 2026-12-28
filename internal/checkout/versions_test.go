package checkout

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestVersions(t *testing.T) {
	approved := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("approved")))
	foreign := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("foreign")))
	marker := "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b"
	allowed := map[string]string{approved: "approved", marker: "provisioning-marker"}
	for _, tc := range []struct {
		name  string
		row   Version
		valid bool
	}{
		{"U01", Version{foreign, []string{}}, false},
		{"U02", Version{foreign, []string{"unrelated"}}, false},
		{"U26", Version{approved, []string{"unreviewed"}}, false},
		{"approved tagged", Version{approved, []string{"approved"}}, true},
		{"approved untagged", Version{approved, []string{}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateVersions([]Version{tc.row}, allowed); (err == nil) != tc.valid {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}
