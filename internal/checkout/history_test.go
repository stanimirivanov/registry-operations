package checkout

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func historical(t *testing.T) map[string][]Version {
	t.Helper()
	raw, err := os.ReadFile("testdata/history.txt")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]Version{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Fields(line)
		pkg := fixturePackage + "/" + fields[0]
		rows[pkg] = append(rows[pkg], Version{fields[2], []string{fields[1]}})
	}
	if len(rows) != 2 || len(rows[fixtureArgo]) != 6 || len(rows[fixtureReleases]) != 6 {
		t.Fatal("expected six prior bindings in each package")
	}
	return rows
}
func TestHistory(t *testing.T) {
	for pkg, rows := range historical(t) {
		if len(rows) != 6 {
			t.Fatal("incomplete oracle")
		}
		if err := checkHistory(pkg, rows); err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			partial := slices.Delete(slices.Clone(rows), i, i+1)
			if err := checkHistory(pkg, partial); err == nil {
				t.Errorf("%s missing %s accepted", pkg, rows[i].Tags[0])
			}
		}
	}
}
