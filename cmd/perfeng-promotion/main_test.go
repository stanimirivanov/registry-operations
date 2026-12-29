package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPreviewRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		code   int
		reason string
	}{
		{"C01", []string{"--preview-checkout", t.TempDir()}, 1, "proof bundle differs from the Operations receipt"},
		{"C02", []string{"--preview-checkout", t.TempDir(), "another-digest"}, 2, "no digest overrides"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := run(tc.args, strings.NewReader("unreviewed bundle"), &out, &diag)
			if code != tc.code || out.Len() != 0 || !strings.Contains(diag.String(), tc.reason) {
				t.Fatalf("code %d out %q diagnostics %q", code, out.String(), diag.String())
			}
		})
	}
}

func TestFrozenPromotion(t *testing.T) {
	for _, tc := range []struct {
		name, argo, releases, reason string
		code                         int
	}{
		{"U14", "absent", "2", "--argo-id", 2},
		{"U15", "1", "absent", "--releases-id", 2},
		{"reviewed IDs remain frozen", "1", "2", "frozen", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := run([]string{"--promote-checkout", ".", "--argo-id", tc.argo, "--releases-id", tc.releases}, strings.NewReader(""), &out, &diag)
			if code != tc.code || out.Len() != 0 || !strings.Contains(diag.String(), tc.reason) {
				t.Fatalf("status %d diagnostics %q", code, diag.String())
			}
		})
	}
}
