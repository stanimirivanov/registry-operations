// Command verify checks the test event stream and the installed CLI outside the checkout.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const module = "github.com/stanimirivanov/registry-operations/"

var required = map[string][]string{
	"cmd/rehearse-private":       {"TestInstalledRehearsal"},
	"cmd/registry-qualification": {"TestInstalledReplay/alias", "TestInstalledReplay/delete", "TestInstalledReplay/provision", "TestInstalledReplay/bootstrap"},
	"internal/promotion":         {"TestRecordedGraph", "TestSecondPlatform", "TestOfflineCosign/verify-signature", "TestOfflineCosign/verify-issuer", "TestOfflineCosign/verify-identity", "TestOfflineResume", "TestOfflineHolds"},
	"internal/strictjson":        {"TestDocumentEncoding"},
	"internal/ociread":           {"TestReadBudget", "TestBoundedCommand"},
	"internal/retained": {
		"TestCompletedRead", "TestDeadlineAndReaping/false", "TestDeadlineAndReaping/true",
		"TestRetainedLayouts/oversize", "TestRetainedLayouts/repeat", "TestUnreviewedSelection", "TestRetainedLayouts/invalid-utf8",
		"TestRetainedLayouts/manifest-fields/config", "TestRetainedLayouts/manifest-fields/digest",
		"TestRetainedLayouts/proof-media/manifest", "TestRetainedLayouts/proof-media/artifact", "TestRetainedLayouts/proof-media/subject", "TestRetainedLayouts/proof-media/config", "TestRetainedLayouts/proof-media/layer",
		"TestRetainedLayouts/subject", "TestRetainedLayouts/materials", "TestRetainedLayouts/signer",
		"TestRetainedLayouts/dsse/envelope", "TestRetainedLayouts/dsse/payload", "TestRetainedLayouts/dsse/type",
		"TestRetainedLayouts/missing-layer", "TestRetainedLayouts/interruption-conflict",
		"TestAmbiguousStatementRefused",
	},
	"cmd/perfeng-promotion": {"TestPreviewRefusals/C01", "TestPreviewRefusals/C02", "TestFrozenPromotion/U14", "TestFrozenPromotion/U15", "TestFrozenPromotion/reviewed_IDs_remain_frozen"},
	"internal/checkout": {
		"TestReviewedCheckoutIdentity",
		"TestArgoConfigJSON/enrollment", "TestArgoConfigJSON/workload",
		"TestArgoConfigJSON/enrollment/malformed", "TestArgoConfigJSON/enrollment/duplicate",
		"TestArgoConfigJSON/workload/malformed", "TestArgoConfigJSON/workload/duplicate",
		"TestManifestWireNames", "TestManifestWireNames/conflicting-config", "TestManifestWireNames/manifest/config", "TestManifestWireNames/manifest/layers",
		"TestManifestWireNames/manifest/schemaVersion", "TestManifestWireNames/manifest/mediaType", "TestManifestWireNames/manifest/artifactType", "TestManifestWireNames/manifest/subject",
		"TestManifestWireNames/config/digest", "TestManifestWireNames/config/size", "TestManifestWireNames/config/mediaType",
		"TestManifestWireNames/layers/digest", "TestManifestWireNames/layers/size", "TestManifestWireNames/layers/mediaType",
		"TestManifestWireNames/subject/digest", "TestManifestWireNames/subject/size", "TestManifestWireNames/subject/mediaType",
		"TestSourceBounds", "TestLayoutReadLimit/exact", "TestLayoutReadLimit/over", "TestLayoutReadLimit/short", "TestLayoutReadLimit/changed", "TestLayoutReadLimit/restored", "TestCatalogCanonicalFields", "TestCatalogCanonicalFields/id", "TestCatalogCanonicalFields/login", "TestCatalogCanonicalFields/tags",
		"TestPreviewInventory/valid", "TestPreviewInventory/checkout_installer_config", "TestPreviewInventory/checkout_enrollment_layer", "TestPreviewInventory/checkout_workload_layer",
		"TestVersions/U01", "TestVersions/U02", "TestLostAcknowledgement/synthetic",
		"TestStagingPreflight/releases/untagged", "TestStagingPreflight/releases/identity",
		"TestStagingPreflight/argo/absent", "TestStagingPreflight/releases/absent",
		"TestStagingPreflight/argo/public", "TestStagingPreflight/releases/public",
		"TestStagingPreflight/argo/complete-public", "TestStagingPreflight/releases/complete-public",
		"TestCatalogPages/2", "TestCatalogPages/3", "TestCatalogHTTP/404", "TestCatalogHTTP/403", "TestCatalogHTTP/500",
		"TestEnrollmentRequest", "TestRegistryBlobReadback", "TestRegistryReferrer",
		"TestChangedProofBeforeStaging", "TestVerifyAndCorruption/U23", "TestVerifyAndCorruption/U24", "TestVerifyAndCorruption/U25", "TestVersions/U26",
		"TestMarkerRetirement", "TestMarkerRetirement/U28", "TestMarkerRetirement/U29", "TestMarkerRetirement/U30",
		"TestHistoricalAttemptRecorded", "TestAppendRecovery", "TestMissingHistoryStopsAllWrites", "TestAppendRecovery/wrong-id", "TestAppendRecovery/foreign-version",
		"TestHistory", "TestMissingResolvedHistory", "TestHistoryChangesBeforeFirstWrite",
	},
}

func evidence(input io.Reader) error {
	passed := map[string]bool{}
	decoder := json.NewDecoder(input)
	for {
		var event struct{ Action, Package, Test string }
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := event.Package + "/" + event.Test
		switch event.Action {
		case "pass":
			passed[name] = true
		case "fail", "skip":
			if event.Test != "" || event.Action == "fail" {
				return fmt.Errorf("%s: %s", name, event.Action)
			}
		}
	}
	for pkg, tests := range required {
		for _, test := range tests {
			if !passed[module+pkg+"/"+test] {
				return fmt.Errorf("missing passing case %s/%s", pkg, test)
			}
		}
	}
	return nil
}

func installed(binary string) error {
	path, err := filepath.Abs(binary)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "promotion-controls-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, tc := range []struct {
		args   []string
		code   int
		reason string
	}{
		{[]string{"--help"}, 0, "--preview-checkout"},
		{[]string{"--preview-checkout", "."}, 1, "proof bundle differs from the Operations receipt"},
		{[]string{"--preview-checkout", ".", "another-digest"}, 2, "no digest overrides"},
		{[]string{"--promote-checkout", ".", "--argo-id", "absent", "--releases-id", "2"}, 2, "--argo-id"},
		{[]string{"--promote-checkout", ".", "--argo-id", "1", "--releases-id", "absent"}, 2, "--releases-id"},
		{[]string{"--promote-checkout", ".", "--argo-id", "1", "--releases-id", "2"}, 1, "frozen"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, path, tc.args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + dir, "HOME=" + dir}
		if len(tc.args) == 2 {
			cmd.Stdin = strings.NewReader("unreviewed bundle")
		}
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		err := cmd.Run()
		cancel()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
			return fmt.Errorf("%v unexpected exit: %v", tc.args, err)
		}
		if tc.code == 0 {
			if !strings.Contains(out.String(), tc.reason) || diag.Len() != 0 {
				return fmt.Errorf("unexpected help output")
			}
		} else if out.Len() != 0 || !strings.Contains(diag.String(), tc.reason) {
			return fmt.Errorf("%v unexpected refusal", tc.args)
		}
	}
	return nil
}
func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected installed binary path")
	}
	if err := evidence(os.Stdin); err != nil {
		log.Fatal(err)
	}
	if err := installed(os.Args[1]); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Required promotion cases and installed controls passed")
}
