package promotion_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stanimirivanov/registry-operations/internal/promotion"
)

//go:embed testdata/complete.json
var example []byte

// Detached offline fixture evidence. The lookup cannot select its own key.
const (
	publicKey          = "2ba4a1fbbed01fb9a8ab634e8bdf5093b8d26549d41f4cb0c3f861d98fb27bc5"
	signature          = "2a5c78f020f69c32388df0864d7f2d88271d418a59a6fbfd6cc869a939dda24f5224b732705969aecaf18668085652513d1c00faafe98f92197a6e2ba199f702"
	candidateSignature = "cfd1d777d4c59b086d8e8459ef5cc18455b98046d07a6c8e800d79c7b1407b946e0dd7031d297893a8a5d092b0073024498c45c4b88d5ff7407eb965f4dea40e"
)

func decode(t *testing.T, value string) []byte {
	t.Helper()
	data, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func control(t *testing.T) (ed25519.PublicKey, promotion.SignedRecord) {
	t.Helper()
	return decode(t, publicKey), promotion.SignedRecord{Payload: example, Signature: decode(t, signature)}
}

// Independently authenticated counterexample. Only the retained address
// for D changes, leaving its digest and all other request facts intact.
func candidateDestination(t *testing.T) promotion.SignedRecord {
	t.Helper()
	return promotion.SignedRecord{
		Payload:   bytes.Replace(example, []byte("qualification-a-retained/releases@"), []byte("qualification-a/releases@"), 1),
		Signature: decode(t, candidateSignature),
	}
}

func recoverExample(t *testing.T, key ed25519.PublicKey, records ...promotion.SignedRecord) (promotion.Result, error) {
	t.Helper()
	request, err := promotion.OfflinePerfeng(selected())
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	result, err := request.Resolve(key, func(id string) ([]promotion.SignedRecord, error) {
		reads++
		if id != exampleID {
			t.Fatalf("unexpected custody key %q", id)
		}
		return records, nil
	})
	if reads != 1 {
		t.Fatalf("got %d custody reads, want one", reads)
	}
	return result, err
}

func checkControl(t *testing.T) promotion.Result {
	t.Helper()
	key, record := control(t)
	result, err := recoverExample(t, key, record)
	if err != nil {
		t.Fatal(err)
	}
	const candidate = "ghcr.io/stanimirivanov/registry-qualification-a/"
	const retained = "ghcr.io/stanimirivanov/registry-qualification-a-retained/"
	s := selected()
	want := [4]promotion.Mapping{
		{Role: "installer", Source: candidate + "releases@" + s.Descriptor, Retained: retained + "releases@" + s.Descriptor},
		{Role: "provenance", Source: candidate + "releases@" + s.Proof, Retained: retained + "releases@" + s.Proof},
		{Role: "workload", Source: candidate + "argo@" + s.Workload, Retained: retained + "argo@" + s.Workload},
		{Role: "enrollment", Source: candidate + "argo@" + s.Enrollment, Retained: retained + "argo@" + s.Enrollment},
	}
	if result.Mappings() != want {
		t.Fatalf("incorrect recovered mappings: %v", result.Mappings())
	}
	if result.RequestID() != exampleID {
		t.Fatal("result lost its request identity")
	}
	return result
}

func TestRecoverComplete(t *testing.T) { t.Log(checkControl(t).RequestID()) }

func ExampleRequest_Resolve() {
	// The reviewed selection and trusted key come from outside custody.
	request, err := promotion.OfflinePerfeng(selected())
	if err != nil {
		panic(err)
	}
	key, err := hex.DecodeString(publicKey)
	if err != nil {
		panic(err)
	}
	sig, err := hex.DecodeString(signature)
	if err != nil {
		panic(err)
	}
	result, err := request.Resolve(key, func(id string) ([]promotion.SignedRecord, error) {
		if id != exampleID {
			return nil, nil
		}
		return []promotion.SignedRecord{{Payload: example, Signature: sig}}, nil
	})
	if err != nil {
		panic(err)
	}
	for _, mapping := range result.Mappings() {
		fmt.Println(mapping.Role, mapping.Retained)
	}
	// Output:
	// installer ghcr.io/stanimirivanov/registry-qualification-a-retained/releases@sha256:0e12d0177a9f12771fdc702fafe5357c8fd1032c5859fbd45536bf7e942e0d43
	// provenance ghcr.io/stanimirivanov/registry-qualification-a-retained/releases@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
	// workload ghcr.io/stanimirivanov/registry-qualification-a-retained/argo@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc
	// enrollment ghcr.io/stanimirivanov/registry-qualification-a-retained/argo@sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd
}

func TestRecoveryAfterClientLoss(t *testing.T) {
	// Let the first client exit. Neither process inherits more than the test
	// binary with its independent selection, custody fixture and trust root.
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, run := range []string{"^TestRecoverComplete$", "^(TestRecoverComplete|TestRequireCompleteMapping|TestRequireTrustedCustody)$"} {
		cmd := exec.CommandContext(ctx, binary, "-test.v", "-test.run="+run)
		cmd.Dir = t.TempDir()
		cmd.Env = []string{"PATH="}
		output, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(output, []byte(exampleID)) {
			t.Fatalf("isolated replay: %v\n%s", err, output)
		}
		entries, err := os.ReadDir(cmd.Dir)
		if err != nil || len(entries) != 0 {
			t.Fatal("replay did not leave its empty directory intact")
		}
	}
}

func TestRequireTrustedCustody(t *testing.T) {
	key, record := control(t)
	other, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		root    ed25519.PublicKey
		records []promotion.SignedRecord
	}{
		{"changed trust root", other, []promotion.SignedRecord{record}},
		{"replaced custody", key, []promotion.SignedRecord{{Payload: example, Signature: ed25519.Sign(private, example)}}},
		{"edited bytes", key, []promotion.SignedRecord{{Payload: bytes.Replace(example, []byte("offline-reader"), []byte("other-reader"), 1), Signature: record.Signature}}},
		{"no signature", key, []promotion.SignedRecord{{Payload: example}}},
		{"no record", key, nil},
		{"duplicate completions", key, []promotion.SignedRecord{record, record}},
		{"conflicting completions", key, []promotion.SignedRecord{record, candidateDestination(t)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := recoverExample(t, tc.root, tc.records...)
			if !errors.Is(err, promotion.ErrCustody) || result.Mappings() != [4]promotion.Mapping{} {
				t.Fatalf("untrusted result returned, err = %v", err)
			}
			checkControl(t)
		})
	}
}

// Use a fresh test custodian to distinguish policy refusals from bad signatures.
func resolveSigned(t *testing.T, payload []byte) (promotion.Result, error) {
	t.Helper()
	key, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return recoverExample(t, key, promotion.SignedRecord{Payload: payload, Signature: ed25519.Sign(private, payload)})
}

func refuseRecord(t *testing.T, payload []byte) {
	t.Helper()
	if bytes.Equal(payload, example) {
		t.Fatal("fixture did not change")
	}
	result, err := resolveSigned(t, payload)
	original, known := result.Original()
	if !errors.Is(err, promotion.ErrRecord) || result.RequestID() != "" ||
		result.Mappings() != [4]promotion.Mapping{} || result.Readback() != (promotion.Readback{}) ||
		known || original != (promotion.Observation{}) || result.Attempts() != nil {
		t.Fatalf("expected ErrRecord without evidence, got %v", err)
	}
	checkControl(t)
}

func TestRequireExpectedRequest(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"result version", "promotion-result/v1", "promotion-result/v2"},
		{"request ID", exampleID, selected().Descriptor},
		{"enrollment version", "perfeng-private/v1", "perfeng-private/v2"},
		{"revision", "31ac40bb", "31ac40bc"},
		{"project", `"project": "perfeng"`, `"project": "tenant-b"`},
		{"channel", `"channel": "qualification"`, `"channel": "production"`},
		{"publisher", `"publisher": "stanimirivanov/perfeng-deploy"`, `"publisher": "other/perfeng-deploy"`},
		{"builder", "qualify-candidate.yml", "another.yml"},
		{"issuer", "token.actions.githubusercontent.com", "example.invalid"},
		{"approved statement", "4315ad53", "4315ad54"},
		{"policy", "perfeng-qualification/v1", "perfeng-qualification/v2"},
		{"candidate package ID", `"id": 101`, `"id": 103`},
		{"retained package ID", `"id": 202`, `"id": 204`},
		{"package name", "qualification-a-retained/argo", "qualification-b-retained/argo"},
		{"visibility", `"private"`, `"public"`},
		{"proof for same descriptor", selected().Proof, selected().Workload},
		{"inventory", selected().Inventory, selected().Workload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refuseRecord(t, bytes.Replace(example, []byte(tc.from), []byte(tc.to), 1))
		})
	}
}

func TestRequireCompleteMapping(t *testing.T) {
	t.Run("candidate with identical bytes", func(t *testing.T) {
		key, _ := control(t)
		result, err := recoverExample(t, key, candidateDestination(t))
		if !errors.Is(err, promotion.ErrRecord) || result.Mappings() != [4]promotion.Mapping{} {
			t.Fatalf("expected authenticated destination refusal, got %v", err)
		}
		checkControl(t)
	})
	for _, tc := range []struct{ name, from, to string }{
		{"different source", "qualification-a/argo@", "qualification-b/argo@"},
		{"wrong retained package", "qualification-a-retained/argo@", "qualification-a-retained/releases@"},
		{"changed digest", "releases@sha256:bbbb", "releases@sha256:bbba"},
		{"duplicate role", `"role": "enrollment"`, `"role": "workload"`},
		{"unknown role", `"role": "workload"`, `"role": "layer"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refuseRecord(t, bytes.Replace(example, []byte(tc.from), []byte(tc.to), 1))
		})
	}

	start := bytes.Index(example, []byte(`"mappings": [`)) + len(`"mappings": [`)
	end := start + bytes.Index(example[start:], []byte("]"))
	first, rest, ok := bytes.Cut(example[start:end], []byte("},"))
	if !ok {
		t.Fatal("missing example mappings")
	}
	first = append(bytes.Clone(first), '}')
	withMappings := func(mappings ...[]byte) []byte {
		return bytes.Replace(example, example[start:end], bytes.Join(mappings, []byte(",")), 1)
	}
	t.Run("missing", func(t *testing.T) { refuseRecord(t, withMappings(rest)) })
	t.Run("extra", func(t *testing.T) { refuseRecord(t, withMappings(first, rest, first)) })
	t.Run("reordered", func(t *testing.T) {
		result, err := resolveSigned(t, withMappings(rest, first))
		if err != nil || result.Mappings()[0].Role != "installer" {
			t.Fatalf("cannot resolve by role: %v", err)
		}
	})
}

func TestRecordIsUnambiguousAndBounded(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"duplicate project", `"project":`, `"project":"other","project":`},
		{"duplicate completion", `"completion":`, `"completion":{},"completion":`},
		{"duplicate role key", `"role":`, `"role":"invalid","role":`},
		{"invalid UTF-8", "offline-reader", "offline-\xff"},
		{"trailing document", "\n}\n", "\n}\n{}"},
		{"fractional package ID", `"id": 101`, `"id": 101.0`},
		{"overflowing package ID", `"id": 101`, `"id": 18446744073709551616`},
		{"installation authority", `"completion":`, `"install":true,"completion":`},
		{"missing original field", `"original": {"run": 71, "attempt": 2},`, ""},
		{"confusable field", `"readback":`, `"Readback":`},
		{"null history", `"failed": []`, `"failed": null`},
		{"truncated", "promotion-result/v1\"", "promotion-result/v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refuseRecord(t, bytes.Replace(example, []byte(tc.from), []byte(tc.to), 1))
		})
	}
	const limit = 64 << 10
	padded := append(bytes.Clone(example), bytes.Repeat([]byte(" "), limit-len(example))...)
	if _, err := resolveSigned(t, padded); err != nil {
		t.Fatal("refused exact limit", err)
	}
	refuseRecord(t, append(padded, ' '))
}

func TestRefuseBeforeLookup(t *testing.T) {
	request, err := promotion.OfflinePerfeng(selected())
	if err != nil {
		t.Fatal(err)
	}
	key, record := control(t)
	unexpected := func(string) ([]promotion.SignedRecord, error) {
		t.Error("called custody with incomplete prerequisites")
		return []promotion.SignedRecord{record}, nil
	}
	if _, err := (promotion.Request{}).Resolve(key, unexpected); !errors.Is(err, promotion.ErrSelection) {
		t.Error("missing selection")
	}
	if _, err := request.Resolve(nil, unexpected); !errors.Is(err, promotion.ErrCustody) {
		t.Error("missing root")
	}
	if _, err := request.Resolve(key, nil); !errors.Is(err, promotion.ErrCustody) {
		t.Error("missing lookup")
	}
}

func TestUnavailableCustody(t *testing.T) {
	request, err := promotion.OfflinePerfeng(selected())
	if err != nil {
		t.Fatal(err)
	}
	key, record := control(t)
	reads := 0
	result, err := request.Resolve(key, func(id string) ([]promotion.SignedRecord, error) {
		reads++
		return []promotion.SignedRecord{record}, errors.New("private backend details")
	})
	if reads != 1 || err != promotion.ErrCustody || result.Mappings() != [4]promotion.Mapping{} {
		t.Fatal("used incomplete lookup or exposed custody details")
	}
	checkControl(t)
}
