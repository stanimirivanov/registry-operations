package checkout

import (
	"encoding/base64"
	"errors"
)

type request struct {
	args  []string
	stdin []byte
}

// enrollmentRequest only prepares an inert request. It has no execution capability.
func enrollmentRequest(bundle []byte, receipt string) (*request, error) {
	if descriptor(bundleType, bundle).Digest != receipt {
		return nil, errors.New("proof bundle differs from the Operations receipt")
	}
	return &request{[]string{"gh", "secret", "set", "PERFENG_CHECKOUT_PROOF_B64", "--repo", "stanimirivanov/registry-operations", "--env", "perfeng-public-promotion"}, []byte(base64.StdEncoding.EncodeToString(bundle))}, nil
}
