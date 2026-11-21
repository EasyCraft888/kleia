package anthropic_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Réponses réelles de l'API Anthropic, enregistrées dans testdata/recorded :
//
//	KLEIA_RECORD=1 ANTHROPIC_API_KEY=… go test ./internal/modules/providers/anthropic -run Recorded
//
// Sans KLEIA_RECORD, les cassettes sont rejouées sans réseau.
const recordedModel = "claude-haiku-5-5"

func recordedAdapter(t *testing.T, name string) *anthropic.Adapter {
	t.Helper()
	path := filepath.Join("testdata", "recorded", name+".cassette")
	key := "absente"
	if cassette.Recording() {
		key = os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			t.Skip("ANTHROPIC_API_KEY absente : enregistrement impossible")
		}
	} else if _, err := os.Stat(path); err != nil {
		t.Skipf("cassette %s absente : enregistrer avec %s=1", path, cassette.RecordEnv)
	}
	a, err := anthropic.New(secrets{"anthropic": key}, anthropic.Config{
		APIKey: "anthropic", Model: recordedModel,
		HTTPClient: &http.Client{Transport: &cassette.Transport{Path: path}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRecordedText(t *testing.T) {
	a := recordedAdapter(t, "anthropic_text")
	events := collect(t, a, ports.Request{MaxTokens: 1000, Messages: []ports.Message{userText("Réponds uniquement par le mot : bonjour")}})
	var text string
	var done ports.Done
	for _, e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			text += e.Text
		case ports.Done:
			done = e
		case ports.Failure:
			t.Fatalf("échec : %v", e.Err)
		}
	}
	if text == "" || done.Reason != ports.StopEndTurn {
		t.Errorf("texte %q, fin %+v", text, done)
	}
}

func TestRecordedToolCall(t *testing.T) {
	a := recordedAdapter(t, "anthropic_tool")
	events := collect(t, a, ports.Request{
		MaxTokens: 2000,
		Messages:  []ports.Message{userText("Lis le fichier notes.txt avec l'outil files.read.")},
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
			t.Fatalf("échec : %v", e.Err)
		}
	}
	if call == nil || call.Name != "files.read" {
		t.Fatalf("aucun appel de files.read : %#v", events)
	}
}
