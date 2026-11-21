package openai_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
		"anthropic/claude-opus-5-5": {Tools: true, Images: true, ContextWindow: 1_000_000},
		"meta/llama-tiny":           {Tools: false, Images: false, ContextWindow: 8192},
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
		"qwen3-8b":     {Tools: true, ContextWindow: 32768},
		"gemma-vision": {Images: true, ContextWindow: 8192},
	} {
		a, _ := openai.New(nil, openai.Config{BaseURL: srv.URL + "/v1", Model: model})
		if got, err := a.Discover(context.Background()); err != nil || got != want {
			t.Errorf("%s : %+v, %v", model, got, err)
		}
	}
}
