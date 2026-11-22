package sqlite

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// The view data of a tool result is stored under "raw" and read back as is
// (ADR 0011).
func TestToolResultDataRoundTrip(t *testing.T) {
	want := []ports.Part{ports.ToolResultPart{
		CallID: "call-1", Content: "1. First", Untrusted: true,
		Data: json.RawMessage(`{"results":[{"title":"First","url":"https://a.example","snippet":"Alpha."}]}`),
	}}
	raw, err := encodeParts(want)
	if err != nil {
		t.Fatal(err)
	}
	var stored []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored[0]["raw"]; !ok {
		t.Fatalf("the view data is not stored under raw: %s", raw)
	}
	if _, ok := stored[0]["data"]; ok {
		t.Fatalf("the view data is stored under data, the key of images: %s", raw)
	}
	got, err := decodeParts(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts %+v, want %+v", got, want)
	}
}

// A tool result saved before ADR 0011 has no "raw": it decodes without data.
func TestOldToolResultHasNoData(t *testing.T) {
	got, err := decodeParts([]byte(`[{"type":"tool_result","callId":"call-1","content":"text","untrusted":true}]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []ports.Part{ports.ToolResultPart{CallID: "call-1", Content: "text", Untrusted: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts %+v, want %+v", got, want)
	}
}
