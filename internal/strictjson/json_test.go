package strictjson

import (
	"encoding/json"
	"testing"
)

func TestDocumentEncoding(t *testing.T) {
	for _, raw := range []string{"{\"value\":\"\xff\"}", "{\"\xc3\":1}", `{"value":1,"value":2}`, `{} []`} {
		var dst any
		if err := Decode([]byte(raw), &dst); err == nil || dst != nil {
			t.Errorf("accepted malformed document %q", raw)
		}
	}
	var got map[string]any
	if err := Decode([]byte(`{"label":"東京 🦊 �","value":900719925474099312345}`), &got); err != nil || got["label"] != "東京 🦊 �" || got["value"] != json.Number("900719925474099312345") {
		t.Fatal(got, err)
	}
}
