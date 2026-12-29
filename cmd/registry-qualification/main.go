// Command registry-qualification checks recorded synthetic observations only.
// It has no registry transport, administrative client or promotion entry point.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
)

const (
	argo       = "registry-qualification-a-retained/argo"
	grant      = "registry-qualification-a-bootstrap/visibility"
	workload   = "sha256:d22c495257be1bf0c1fb7e35b2248ac8bd331d0e45eab6d1e4404052537f0a71"
	enrollment = "sha256:4a6c4d0b36c9ddc39b697f8c2ce794cc0eb1d0d7bbc9d6f271d4d071feb052c9"
	marker     = "sha256:06abeb3de53f2649fb3a7a5ceee742e93ddc337598a3b84cf7304c4beee5309b"
	disposable = "sha256:e39955ebc3175076f7a278a8945d05aaa44a8252ad5fca2a0de1a9d66c8d9cec"
)

type event struct {
	Phase      string `json:"phase"`
	Actor      string `json:"actor"`
	Package    string `json:"package"`
	Visibility string `json:"visibility"`
	Tag        string `json:"tag"`
	Version    uint64 `json:"version,omitempty"`
	Before     string `json:"before,omitempty"`
	Resolved   string `json:"resolved,omitempty"`
	Status     int    `json:"status,omitempty"`
	Reader     string `json:"reader"`
	Observed   string `json:"observed"`
	Run        uint64 `json:"run,omitempty"`
	Prior      uint64 `json:"prior,omitempty"`
	ID         uint64 `json:"id,omitempty"`
	Attempt    uint64 `json:"attempt,omitempty"`
	Link       string `json:"link,omitempty"`
	Versions   int    `json:"versions,omitempty"`
}

func alias(rows []event) bool {
	if len(rows) == 0 {
		return false
	}
	prior := rows[0].Before
	for _, row := range rows {
		want := event{Actor: "operations", Package: argo, Visibility: "private", Tag: "qualification-discovery", Reader: "packages-read", Phase: row.Phase, Before: prior}
		switch {
		case row.Phase == "seed" && (prior == "absent" || prior == workload):
			want.Resolved = workload
		case row.Phase == "move" && (prior == workload || prior == enrollment):
			want.Resolved = enrollment
		default:
			return false
		}
		want.Observed = want.Resolved
		if row != want {
			return false
		}
		prior = want.Resolved
	}
	return true
}

var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func bootstrap(rows []event) bool {
	if len(rows) == 0 {
		return false
	}
	first := rows[0]
	if first.Run == 0 || first.Attempt == 0 {
		return false
	}
	tag := fmt.Sprintf("fixture-%d-%d", first.Run, first.Attempt)
	kinds := []string{"argo", "releases"}
	if first.Phase == "grant-test" {
		kinds = []string{"visibility"}
	} else if first.Phase != "retained" {
		return false
	}
	if len(rows) != len(kinds) || len(rows) == 2 && rows[0].Resolved == rows[1].Resolved {
		return false
	}
	for i, kind := range kinds {
		row := rows[i]
		want := event{Phase: first.Phase, Actor: "operations", Package: "registry-qualification-a-retained/" + kind, Visibility: "private", Tag: tag, Resolved: row.Resolved, Reader: "packages-read", Observed: kind + " " + tag + "\n", Run: first.Run, Attempt: first.Attempt}
		if kind == "visibility" {
			want.Package = grant
			if row.Visibility == "public" {
				want.Visibility = "public"
			}
		}
		if !digest.MatchString(row.Resolved) || row != want {
			return false
		}
	}
	return true
}

// Require both sides of each paired control. The second observation must
// name the successful first run and the very same disposable version.
func paired(name string, rows []event) bool {
	if len(rows) != 2 {
		return false
	}
	a, b := rows[0], rows[1]
	if a.Run == 0 || b.Run == 0 || a.Run == b.Run {
		return false
	}
	var first, last event
	switch name {
	case "delete":
		if a.Status != 403 && a.Status != 404 {
			return false
		}
		first = event{Phase: "deny", Actor: "publisher", Package: grant, Visibility: "private", Tag: "fixture-48046182811-1", Version: 1722345915, Before: disposable, Status: a.Status, Reader: "packages-read", Observed: disposable, Run: a.Run}
		last = first
		last.Phase, last.Actor, last.Observed = "control", "admin", "404"
	case "provision":
		tag := fmt.Sprintf("operations-write-%d", a.Run)
		first = event{Phase: "write", Actor: "9111727", Package: "registry-qualification-owner-68-rd3cpkcb", Visibility: "private", Tag: tag, Version: 1733707143, Before: "provisioning-marker", Resolved: marker, Reader: "packages-read", Observed: marker, Run: a.Run, ID: 17785870, Attempt: 1, Link: "none", Versions: 1}
		last = first
		last.Phase, last.Before, last.Link = "retire", "provisioning-marker,"+tag, "1487521488/stanimirivanov/registry-operations"
		last.Observed = "404,zero versions,no tags"
	default:
		return false
	}
	last.Status, last.Run, last.Prior = 204, b.Run, a.Run
	return a == first && b == last
}

func replay(name string, input io.Reader) bool {
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(input, limit+1))
	var rows []event
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &rows) != nil {
		return false
	}
	// Canonical records forbid alternate keys, duplicate evidence or extra grants.
	var compact bytes.Buffer
	encoded, err := json.Marshal(rows)
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), encoded) {
		return false
	}
	switch name {
	case "bootstrap":
		return bootstrap(rows)
	case "alias":
		return alias(rows)
	default:
		return paired(name, rows)
	}
}

func main() {
	if len(os.Args) != 2 || !replay(os.Args[1], os.Stdin) {
		fmt.Fprintln(os.Stderr, "qualification refused")
		os.Exit(1)
	}
	fmt.Println("offline qualification replay passed")
}
