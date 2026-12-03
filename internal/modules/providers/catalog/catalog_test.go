package catalog_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

type noSecrets struct{}

func (noSecrets) Get(context.Context, ports.SecretRef) (string, error) { return "", errors.New("none") }

var settings = ports.Settings{
	DefaultModel: "openrouter/openai/gpt-5-mini",
	Providers: []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"},
		{ID: "openrouter", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1", APIKey: "provider/openrouter", Models: []string{"openai/gpt-5-mini"}},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Models: []string{"qwen3-32b"}},
	},
}

func TestResolve(t *testing.T) {
	cases := map[string]session.Model{
		"openrouter/openai/gpt-5-mini": {Provider: "openrouter", Model: "openai/gpt-5-mini"},
		"qwen3-32b":                    {Provider: "lmstudio", Model: "qwen3-32b"},
		"claude-sonnet-5-5":            {Provider: "anthropic", Model: "claude-sonnet-5-5"},
	}
	for name, want := range cases {
		if got, ok := catalog.Resolve(settings, name); !ok || got != want {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
	if _, ok := catalog.Resolve(settings, "mystery"); ok {
		t.Error("unknown model resolved")
	}
}

func TestDefaultAndLLM(t *testing.T) {
	c := catalog.New(func() ports.Settings { return settings }, noSecrets{})
	def, ok := c.Default()
	if !ok || def.Provider != "openrouter" {
		t.Fatalf("default %+v", def)
	}
	a, err := c.LLM("lmstudio", "qwen3-32b")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := c.LLM("lmstudio", "qwen3-32b")
	if a != b {
		t.Error("adapter not cached")
	}
	if _, err := c.LLM("nope", "x"); !errors.Is(err, catalog.ErrUnknownProvider) {
		t.Errorf("%v", err)
	}
	// Anthropic has no ticked model and is not the default: it offers none.
	models := c.Available()
	if len(models) != 2 || !models[1].Local || models[0].Local {
		t.Errorf("%+v", models)
	}
	empty := catalog.New(func() ports.Settings { return ports.Settings{} }, noSecrets{})
	if _, ok := empty.Default(); ok {
		t.Error("default without provider")
	}
}

// lmstudio answers /api/v0/models/gemma-vision as a VLM, and counts the
// discovery requests; down makes it fail.
type lmstudio struct {
	calls   atomic.Int32
	down    atomic.Bool
	release chan struct{} // nil: answer at once
}

func (s *lmstudio) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.calls.Add(1)
	if s.release != nil {
		<-s.release
	}
	if s.down.Load() {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == "/api/v0/models/gemma-vision" {
		_, _ = io.WriteString(w, `{"id":"gemma-vision","type":"vlm","capabilities":["tool_use"],"max_context_length":8192}`)
		return
	}
	http.NotFound(w, r)
}

func TestCapabilities(t *testing.T) {
	server := &lmstudio{}
	srv := httptest.NewServer(server)
	defer srv.Close()
	current := ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic", Models: []string{"claude-opus-5-5"}},
		{ID: "lm", Kind: "openai", BaseURL: srv.URL + "/v1", Models: []string{"gemma-vision"}},
	}}
	now := time.Unix(0, 0)
	c := catalog.New(func() ports.Settings { return current }, noSecrets{}, catalog.WithClock(func() time.Time { return now }))
	gemma := session.Model{Provider: "lm", Model: "gemma-vision"}
	llm, err := c.LLM("lm", "gemma-vision")
	if err != nil {
		t.Fatal(err)
	}
	if llm.Capabilities().Images {
		t.Error("images before the discovery")
	}

	server.down.Store(true)
	c.Discover(context.Background(), gemma)
	if llm.Capabilities().Images {
		t.Error("images from a server out of reach")
	}
	// A server out of reach is left alone until the retry window ends.
	server.down.Store(false)
	failed := server.calls.Load()
	now = now.Add(catalog.DiscoveryRetry - time.Second)
	c.Discover(context.Background(), gemma)
	if n := server.calls.Load(); n != failed {
		t.Errorf("asked again within the retry window: %d requests, want %d", n, failed)
	}
	now = now.Add(2 * time.Second)
	c.Discover(context.Background(), gemma)
	asked := server.calls.Load()
	c.Discover(context.Background(), gemma)
	c.Discover(context.Background(), session.Model{Provider: "anthropic", Model: "claude-opus-5-5"})
	if got := llm.Capabilities(); !got.Images || got.PDF || got.ContextWindow != 8192 {
		t.Errorf("discovered %+v", got)
	}
	if n := server.calls.Load(); n != asked {
		t.Errorf("asked again after a success: %d requests, want %d", n, asked)
	}
	if got := c.Available(); !got[0].Capabilities.PDF || !got[1].Capabilities.Images {
		t.Errorf("available %+v", got)
	}

	// The setting replaces what the server reports, the rest stays.
	current.Providers[1].NativeAttachments = []ports.AttachmentKind{ports.AttachmentPDF}
	if got := c.Available()[1].Capabilities; got.Images || !got.PDF || !got.Tools {
		t.Errorf("overridden %+v", got)
	}
	current.Providers[1].NativeAttachments = []ports.AttachmentKind{}
	if got := c.Available()[1].Capabilities; got.Images || got.PDF {
		t.Errorf("declared none %+v", got)
	}
}

// A model the server does not know is settled on the defaults and asked
// once, through the API the server answered with for another model.
func TestUnlistedModelIsAskedOnce(t *testing.T) {
	server := &lmstudio{}
	srv := httptest.NewServer(server)
	defer srv.Close()
	current := ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "lm", Kind: "openai", BaseURL: srv.URL + "/v1", Models: []string{"gemma-vision", "missing"}},
	}}
	c := catalog.New(func() ports.Settings { return current }, noSecrets{})
	c.Discover(context.Background(), session.Model{Provider: "lm", Model: "gemma-vision"})
	before := server.calls.Load()
	missing := session.Model{Provider: "lm", Model: "missing"}
	c.Discover(context.Background(), missing)
	c.Discover(context.Background(), missing)
	if n := server.calls.Load() - before; n != 1 {
		t.Errorf("%d requests for the unlisted model, want 1 (LM Studio only, then kept)", n)
	}
	if got := c.Available()[1].Capabilities; got != openai.DefaultCapabilities() {
		t.Errorf("unlisted %+v", got)
	}
	// A settings change of the server asks again.
	current.Providers[0].BaseURL = srv.URL + "/v1/"
	c.Discover(context.Background(), missing)
	if n := server.calls.Load() - before; n == 1 {
		t.Error("not asked again after the server changed")
	}
}

// Concurrent discoveries of a model share one request.
func TestConcurrentDiscoveriesShareOne(t *testing.T) {
	server := &lmstudio{release: make(chan struct{})}
	srv := httptest.NewServer(server)
	defer srv.Close()
	current := ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "lm", Kind: "openai", BaseURL: srv.URL + "/v1", Models: []string{"gemma-vision"}},
	}}
	c := catalog.New(func() ports.Settings { return current }, noSecrets{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { c.Discover(context.Background(), session.Model{Provider: "lm", Model: "gemma-vision"}) })
	}
	for server.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	close(server.release)
	wg.Wait()
	if n := server.calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
	if !c.Available()[0].Capabilities.Images {
		t.Error("not discovered")
	}
}

// A model the catalog builds names its provider, by its id in the settings,
// in every failure (F1-2).
func TestBuiltModelFailuresNameTheirProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, `{"error":"model not found"}`, http.StatusNotFound)
	}))
	defer server.Close()
	current := ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"},
		{ID: "local-box", Kind: "openai", BaseURL: server.URL, Models: []string{"qwen3-32b"}},
	}}
	models := catalog.New(func() ports.Settings { return current }, noSecrets{})

	local, err := models.LLM("local-box", "qwen3-32b")
	if err != nil {
		t.Fatal(err)
	}
	events, err := local.Complete(context.Background(), ports.Request{})
	if err != nil {
		t.Fatal(err)
	}
	var failure error
	for event := range events {
		if failed, ok := event.(ports.Failure); ok {
			failure = failed.Err
		}
	}
	var named *ports.ModelError
	if !errors.As(failure, &named) || named.Provider != "local-box" || !errors.Is(failure, ports.ErrModelNotFound) {
		t.Errorf("failure of the OpenAI-compatible model = %v", failure)
	}

	claude, err := models.LLM("anthropic", "claude-opus-5-5")
	if err != nil {
		t.Fatal(err)
	}
	_, err = claude.Complete(context.Background(), ports.Request{})
	if !errors.As(err, &named) || named.Provider != "anthropic" {
		t.Errorf("failure of the Anthropic model = %v", err)
	}
}
