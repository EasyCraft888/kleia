package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

func TestDiscoverOpenRouter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"data":[
			{"id":"meta/llama-tiny","context_length":8192,"supported_parameters":["temperature"],"architecture":{"input_modalities":["text"]}},
			{"id":"anthropic/claude-opus-5-5","context_length":1000000,"supported_parameters":["tools","temperature"],"architecture":{"input_modalities":["text","image"]}}
		]}`)
	}))
	defer srv.Close()
	for model, want := range map[string]ports.Capabilities{
		"anthropic/claude-opus-5-5": {Tools: true, Images: true, ContextWindow: 1_000_000, MaxImageSide: openai.MaxImageSide},
		"meta/llama-tiny":           {Tools: false, Images: false, ContextWindow: 8192, MaxImageSide: openai.MaxImageSide},
	} {
		a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/api/v1", Model: model})
		got, err := a.Discover(context.Background())
		if err != nil || got != want || a.Capabilities() != want {
			t.Errorf("%s : %+v, %v", model, got, err)
		}
	}
	a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/api/v1", Model: "inconnu"})
	if _, err := a.Discover(context.Background()); !errors.Is(err, openai.ErrModelNotFound) {
		t.Errorf("modèle inconnu : %v", err)
	}
}

func TestDiscoverLMStudio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/models/qwen3-8b":
			_, _ = io.WriteString(w, `{"id":"qwen3-8b","type":"llm","capabilities":["tool_use"],"max_context_length":32768}`)
		case "/api/v0/models/gemma-vision":
			_, _ = io.WriteString(w, `{"id":"gemma-vision","type":"vlm","max_context_length":8192}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for model, want := range map[string]ports.Capabilities{
		"qwen3-8b":     {Tools: true, ContextWindow: 32768, MaxImageSide: openai.MaxImageSide},
		"gemma-vision": {Images: true, ContextWindow: 8192, MaxImageSide: openai.MaxImageSide},
	} {
		a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/v1", Model: model})
		if got, err := a.Discover(context.Background()); err != nil || got != want {
			t.Errorf("%s : %+v, %v", model, got, err)
		}
	}
}

// fixtureServer answers the discovery requests from the hand-written
// fixtures of testdata/discovery, as the given server would.
func fixtureServer(t *testing.T, kind string) *httptest.Server {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "discovery", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case kind == "ollama" && r.Method == http.MethodPost && r.URL.Path == "/api/show":
			var req struct{ Model string }
			_ = json.NewDecoder(r.Body).Decode(&req)
			var shows map[string]json.RawMessage
			_ = json.Unmarshal(read("ollama_show.json"), &shows)
			if m, ok := shows[req.Model]; ok {
				_, _ = w.Write(m)
				return
			}
			http.NotFound(w, r)
		case (kind == "openrouter" || kind == "openai") && r.URL.Path == "/v1/models":
			_, _ = w.Write(read(kind + "_models.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDiscoverAttachmentKinds(t *testing.T) {
	cases := []struct {
		kind, model string
		want        ports.Capabilities
	}{
		{"ollama", "llava", ports.Capabilities{Images: true, ContextWindow: 4096, MaxImageSide: openai.MaxImageSide}},
		{"ollama", "llama3.2", ports.Capabilities{Tools: true, ContextWindow: 131072, MaxImageSide: openai.MaxImageSide}},
		{"openrouter", "google/gemini-2.5-flash", ports.Capabilities{Tools: true, Images: true, PDF: true, ContextWindow: 1048576, MaxImageSide: openai.MaxImageSide}},
		{"openrouter", "openai/gpt-5-mini", ports.Capabilities{Tools: true, Images: true, ContextWindow: 400000, MaxImageSide: openai.MaxImageSide}},
	}
	for _, c := range cases {
		srv := fixtureServer(t, c.kind)
		a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/v1", Model: c.model})
		if got, err := a.Discover(context.Background()); err != nil || got != c.want {
			t.Errorf("%s %s: %+v, %v", c.kind, c.model, got, err)
		}
	}
}

// A server that lists the model without saying what it can do keeps the
// defaults: a provider setting declares what it reads.
func TestDiscoverNotReported(t *testing.T) {
	srv := fixtureServer(t, "openai")
	a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/v1", Model: "gpt-5-mini"})
	if _, err := a.Discover(context.Background()); !errors.Is(err, openai.ErrNotReported) {
		t.Errorf("%v", err)
	}
	if got := a.Capabilities(); got != openai.DefaultCapabilities() {
		t.Errorf("%+v", got)
	}
	ollama := fixtureServer(t, "ollama")
	b, _ := openai.New(nil, openai.Config{BaseURL: ollama.URL + "/v1", Model: "missing"})
	if _, err := b.Discover(context.Background()); !errors.Is(err, openai.ErrModelNotFound) {
		t.Errorf("missing model: %v", err)
	}
}
