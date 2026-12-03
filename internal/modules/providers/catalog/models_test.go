package catalog_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

func TestListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen2.5:7b","capabilities":["completion"]}]}`))
		case "/locked/v1/models", "/locked/api/tags", "/locked/api/v0/models":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := catalog.New(func() ports.Settings { return ports.Settings{} }, noSecrets{})
	ctx := context.Background()

	got, err := c.ListModels(ctx, ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: srv.URL + "/v1"})
	if err != nil || !slices.Equal(got, []string{"qwen2.5:7b"}) {
		t.Errorf("ollama: %v, %v", got, err)
	}
	// A failure names its cause and the provider, as a model call does:
	// the interface reads its model.* code, through agent.Code (F1-4).
	cases := map[string]struct {
		provider ports.ProviderConfig
		sentinel error
		want     errcode.Code
	}{
		"refused":     {ports.ProviderConfig{ID: "x", Kind: "openai", BaseURL: srv.URL + "/locked/v1"}, ports.ErrModelUnauthorized, errcode.ModelUnauthorized},
		"unreachable": {ports.ProviderConfig{ID: "x", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1"}, ports.ErrModelUnreachable, errcode.ModelUnreachable},
		"wrong path":  {ports.ProviderConfig{ID: "x", Kind: "openai", BaseURL: srv.URL + "/nowhere/v1"}, ports.ErrModelNotFound, errcode.ModelNotFound},
		"no key ref":  {ports.ProviderConfig{ID: "anthropic", Kind: "anthropic"}, ports.ErrModelUnauthorized, errcode.ModelUnauthorized},
		"no key":      {ports.ProviderConfig{ID: "or", Kind: "openai", BaseURL: srv.URL + "/v1", APIKey: "provider/or"}, ports.ErrModelUnauthorized, errcode.ModelUnauthorized},
		"bad kind":    {ports.ProviderConfig{ID: "x", Kind: "mystery"}, nil, errcode.ModelFailed},
	}
	for name, test := range cases {
		_, err := c.ListModels(ctx, test.provider)
		if test.sentinel != nil && !errors.Is(err, test.sentinel) {
			t.Errorf("%s: %v, want %v", name, err, test.sentinel)
		}
		coded, ok := agent.Code(err)
		if !ok {
			t.Errorf("%s: no code for %v", name, err)
			continue
		}
		wantProvider := test.provider.ID
		if test.sentinel == nil {
			wantProvider = "" // model.failed names no provider
		}
		if coded.Code != test.want || coded.Params["provider"] != wantProvider {
			t.Errorf("%s: %s %v, want %s", name, coded.Code, coded.Params, test.want)
		}
	}
	// A cancellation stays a cancellation.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.ListModels(cancelled, ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: srv.URL + "/v1"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// An Anthropic provider listed first, without models, no longer answers
// for a model the user picked elsewhere (the Ollama bug).
func TestEffectiveDefault(t *testing.T) {
	anthropicFirst := ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"},
		{ID: "ollama", Kind: "openai", BaseURL: "http://localhost:11434/v1", Models: []string{"qwen2.5:7b"}},
	}}
	cases := map[string]struct {
		s    ports.Settings
		want session.Model
		ok   bool
	}{
		"first picked model": {anthropicFirst, session.Model{Provider: "ollama", Model: "qwen2.5:7b"}, true},
		"the saved default": {func() ports.Settings {
			s := anthropicFirst
			s.DefaultModel = "anthropic/claude-sonnet-5-5"
			return s
		}(), session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, true},
		"claude without picked models": {ports.Settings{Providers: anthropicFirst.Providers[:1]}, session.Model{Provider: "anthropic", Model: "claude-opus-5-5"}, true},
		"anthropic without a key":      {ports.Settings{Providers: []ports.ProviderConfig{{ID: "anthropic", Kind: "anthropic"}}}, session.Model{}, false},
	}
	for name, tc := range cases {
		if got, ok := catalog.EffectiveDefault(tc.s); got != tc.want || ok != tc.ok {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
}

// The default Claude model is offered only when it is the default.
func TestAvailableClaudeDefault(t *testing.T) {
	anthropic := ports.ProviderConfig{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"}
	ollama := ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: "http://localhost:11434/v1", Models: []string{"qwen2.5:7b"}}
	cases := map[string]struct {
		providers []ports.ProviderConfig
		want      []session.Model
	}{
		"with a picked model": {[]ports.ProviderConfig{anthropic, ollama}, []session.Model{{Provider: "ollama", Model: "qwen2.5:7b"}}},
		"anthropic alone":     {[]ports.ProviderConfig{anthropic}, []session.Model{{Provider: "anthropic", Model: "claude-opus-5-5"}}},
	}
	for name, tc := range cases {
		c := catalog.New(func() ports.Settings { return ports.Settings{Providers: tc.providers} }, noSecrets{})
		var got []session.Model
		for _, m := range c.Available() {
			got = append(got, m.Model)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
