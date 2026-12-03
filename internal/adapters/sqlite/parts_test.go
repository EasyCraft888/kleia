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

// The model calls of a tool result (a sub-agent's, ADR 0060) are stored
// with it and read back as is.
func TestToolResultUsageRoundTrip(t *testing.T) {
	want := []ports.Part{ports.ToolResultPart{
		CallID: "call-1", Content: "A and B agree.",
		Usage: []ports.MessageUsage{
			{Provider: "openai", Model: "gpt", InputTokens: 1000, OutputTokens: 500, CacheReadTokens: 100, Cost: 2, Priced: true},
			{Provider: "lmstudio", Model: "qwen", InputTokens: 10, OutputTokens: 5, Local: true, Reported: true, SkillTokens: 3},
		},
	}}
	raw, err := encodeParts(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeParts(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts %+v, want %+v", got, want)
	}
}

// A tool result saved before ADR 0060, or of a tool that called no model,
// has no usage: none is stored, and it decodes without.
func TestToolResultWithoutUsage(t *testing.T) {
	raw, err := encodeParts([]ports.Part{ports.ToolResultPart{CallID: "call-1", Content: "text"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `[{"type":"tool_result","callId":"call-1","content":"text"}]` {
		t.Fatalf("stored %s", raw)
	}
	got, err := decodeParts(raw)
	if err != nil {
		t.Fatal(err)
	}
	if result := got[0].(ports.ToolResultPart); result.Usage != nil {
		t.Fatalf("usage %+v", result.Usage)
	}
}

// A failure marker is stored as {"type":"failure","code","params"} and read
// back as is (ADR 0089).
func TestFailureMarkerRoundTrip(t *testing.T) {
	want := []ports.Part{ports.TurnFailurePart{Code: "agent.turn_limit", Params: map[string]string{"max": "20"}}}
	raw, err := encodeParts(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `[{"type":"failure","code":"agent.turn_limit","params":{"max":"20"}}]` {
		t.Fatalf("stored as %s", raw)
	}
	got, err := decodeParts(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back %#v, want %#v", got, want)
	}
}
