package openai_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// Real responses of OpenRouter, recorded in testdata/recorded:
//
//	KLEIA_RECORD=1 OPENROUTER_API_KEY=… go test ./internal/modules/providers/openai -run Recorded
//
// Without KLEIA_RECORD, the cassettes are replayed without a network.
const recordedModel = "anthropic/claude-haiku-5-5"

func recordedAdapter(t *testing.T, name string) *openai.Adapter {
	t.Helper()
	path := filepath.Join("testdata", "recorded", name+".cassette")
	key := "absente"
	if cassette.Recording() {
		key = os.Getenv("OPENROUTER_API_KEY")
		if key == "" {
			t.Skip("OPENROUTER_API_KEY absente : enregistrement impossible")
		}
	} else if _, err := os.Stat(path); err != nil {
		t.Skipf("cassette %s absente : enregistrer avec %s=1", path, cassette.RecordEnv)
	}
	a, err := openai.New(secrets{"openrouter": key}, openai.Config{
		BaseURL: openai.OpenRouterURL, APIKey: "openrouter", Model: recordedModel,
		HTTPClient: &http.Client{Transport: &cassette.Transport{Path: path}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRecordedText(t *testing.T) {
	a := recordedAdapter(t, "openrouter_text")
	events := collect(t, a, ports.Request{MaxTokens: 50, Messages: []ports.Message{user("Réponds uniquement par le mot : bonjour")}})
	var text string
	var done ports.Done
	for _, e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			text += e.Text
		case ports.Done:
			done = e
		case ports.Failure:
			t.Fatalf("failure: %v", e.Err)
		}
	}
	if text == "" || done.Reason != ports.StopEndTurn || done.Usage.OutputTokens == 0 {
		t.Errorf("texte %q, fin %+v", text, done)
	}
}

func TestRecordedToolCall(t *testing.T) {
	a := recordedAdapter(t, "openrouter_tool")
	events := collect(t, a, ports.Request{
		MaxTokens: 200,
		Messages:  []ports.Message{user("Lis le fichier notes.txt avec l'outil files.read.")},
		Tools: []ports.ToolSpec{{
			Name: "files.read", Description: "Lit un fichier texte local",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		}},
	})
	var call *ports.ToolCall
	for _, e := range events {
		switch e := e.(type) {
		case ports.ToolCall:
			call = &e
		case ports.Failure:
			t.Fatalf("failure: %v", e.Err)
		}
	}
	if call == nil || call.Name != "files.read" {
		t.Fatalf("aucun appel de files.read : %#v", events)
	}
	var args struct{ Path string }
	if err := json.Unmarshal(call.Args, &args); err != nil || args.Path == "" {
		t.Errorf("arguments = %s", call.Args)
	}
}
