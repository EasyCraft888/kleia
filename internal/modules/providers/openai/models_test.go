package openai_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/openai"
)

// server answers the given paths with their JSON body; any other path is a 404.
func routes(t *testing.T, paths map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := paths[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if body == "401" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func list(t *testing.T, base string) ([]string, error) {
	t.Helper()
	a, err := openai.New(nil, openai.Config{BaseURL: base + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return a.ListModels(context.Background())
}

func TestListModels(t *testing.T) {
	cases := map[string]struct {
		routes map[string]string
		want   []string
	}{
		"ollama drops the embedders": {map[string]string{
			"/api/tags": `{"models":[{"name":"qwen2.5:7b","capabilities":["completion","tools"]},
				{"name":"nomic-embed-text:latest","capabilities":["embedding"]},
				{"name":"old-embed","details":{"family":"nomic-bert"}},
				{"name":"llama3.2:3b","details":{"family":"llama"}}]}`,
		}, []string{"llama3.2:3b", "qwen2.5:7b"}},
		"lm studio drops the embedders": {map[string]string{
			"/api/v0/models": `{"data":[{"id":"qwen3-32b","type":"llm"},{"id":"gemma-3","type":"vlm"},{"id":"text-embedding-nomic","type":"embeddings"}]}`,
		}, []string{"gemma-3", "qwen3-32b"}},
		"the OpenAI list drops what does not chat": {map[string]string{
			"/v1/models": `{"data":[{"id":"gpt-5"},{"id":"text-embedding-3-small"},{"id":"whisper-1"},{"id":"gpt-5"},{"id":"tts-1"},{"id":"dall-e-3"}]}`,
		}, []string{"gpt-5"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := list(t, routes(t, tc.routes))
			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("ListModels = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestListModelsErrors(t *testing.T) {
	_, err := list(t, routes(t, map[string]string{"/v1/models": "401"}))
	var status *openai.StatusError
	if !errors.As(err, &status) || status.Status != http.StatusUnauthorized {
		t.Errorf("401: %v", err)
	}
	if _, err := list(t, "http://127.0.0.1:1"); err == nil {
		t.Error("an unreachable server listed models")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a, _ := openai.New(nil, openai.Config{BaseURL: routes(t, nil) + "/v1"})
	if _, err := a.ListModels(ctx); err == nil {
		t.Error("a cancelled listing succeeded")
	}
}
