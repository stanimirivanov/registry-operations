package checkout

import (
	"errors"
	"regexp"
)

type Version struct {
	Digest string
	Tags   []string
}

var digestPattern = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

// ValidateVersions checks all active versions, including untagged ones.
func ValidateVersions(rows []Version, allowed map[string]string) error {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		tag, ok := allowed[row.Digest]
		if !ok || !digestPattern.MatchString(row.Digest) {
			return errors.New("unexpected version in checkout package")
		}
		if seen[row.Digest] {
			return errors.New("duplicate checkout package version")
		}
		seen[row.Digest] = true
		if row.Tags == nil || len(row.Tags) > 1 || (len(row.Tags) == 1 && row.Tags[0] != tag) {
			return errors.New("unexpected tag")
		}
	}
	return nil
}
