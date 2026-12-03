package openai_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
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

// A listing failure names its cause and the provider, as a model call does
// (F1-4): the connection test reads it.
func TestListModelsFailureCause(t *testing.T) {
	refused := routes(t, map[string]string{"/api/tags": "401", "/api/v0/models": "401", "/v1/models": "401"})
	forbidden := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(forbidden.Close)
	stopped := httptest.NewServer(http.NotFoundHandler())
	stopped.Close()
	expired, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	t.Cleanup(cancel)
	cases := map[string]struct {
		base     string
		secrets  ports.Secrets
		ctx      context.Context
		sentinel error
	}{
		"refused key":     {refused, nil, context.Background(), ports.ErrModelUnauthorized},
		"missing key":     {routes(t, nil), missingKey{}, context.Background(), ports.ErrModelUnauthorized},
		"wrong address":   {routes(t, nil), nil, context.Background(), ports.ErrModelNotFound},
		"stopped server":  {stopped.URL, nil, context.Background(), ports.ErrModelUnreachable},
		"listing timeout": {routes(t, nil), nil, expired, ports.ErrModelTimeout},
		"forbidden":       {forbidden.URL, nil, context.Background(), nil},
		"unreadable list": {routes(t, map[string]string{"/v1/models": "{"}), nil, context.Background(), nil},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			config := openai.Config{ProviderID: "x", BaseURL: test.base + "/v1"}
			if test.secrets != nil {
				config.APIKey = "provider/x"
			}
			adapter, err := openai.New(test.secrets, config)
			if err != nil {
				t.Fatal(err)
			}
			_, err = adapter.ListModels(test.ctx)
			var named *ports.ModelError
			if !errors.As(err, &named) || named.Provider != "x" {
				t.Fatalf("not a model error of x: %v", err)
			}
			if test.sentinel != nil && !errors.Is(err, test.sentinel) {
				t.Errorf("%v, want %v", err, test.sentinel)
			}
			for _, sentinel := range []error{ports.ErrModelUnauthorized, ports.ErrModelNotFound, ports.ErrModelUnreachable} {
				if test.sentinel == nil && errors.Is(err, sentinel) {
					t.Errorf("%v named the cause %v", err, sentinel)
				}
			}
		})
	}
}

// cancellingTransport answers 404 to any request, cancelling the listing
// once the answer is given.
type cancellingTransport struct{ cancel context.CancelFunc }

func (transport cancellingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.cancel()
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Header: http.Header{}, Request: request}, nil
}

// A listing cancelled after an earlier API failed otherwise (a 404 of
// /api/tags) is a cancellation, not that failure.
func TestListModelsCancelledAfterAFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adapter, err := openai.New(nil, openai.Config{
		ProviderID: "x", BaseURL: "http://localhost:11434/v1",
		HTTPClient: &http.Client{Transport: cancellingTransport{cancel: cancel}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.ListModels(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the cancellation is lost: %v", err)
	}
	var named *ports.ModelError
	if errors.As(err, &named) || errors.Is(err, ports.ErrModelNotFound) {
		t.Errorf("a cancellation recorded as a failure: %v", err)
	}
}
