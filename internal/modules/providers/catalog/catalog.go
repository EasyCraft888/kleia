// Package catalog builds the LLM ports of the providers configured in the
// settings (Anthropic, OpenAI-compatible: OpenAI, OpenRouter, LM Studio, Ollama), with
// retries, resolves the default model and knows the capabilities of each
// model: declared for Anthropic, discovered from the server for the
// OpenAI-compatible providers, overridden by the provider's
// native_attachments setting.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/modelhttp"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/providers/retry"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrUnknownProvider is returned for a provider absent from the settings.
var ErrUnknownProvider = errors.New("catalog: fournisseur inconnu")

// Catalog implements session.Models from the current settings.
type Catalog struct {
	settings func() ports.Settings
	secrets  ports.Secrets
	now      func() time.Time
	// httpClient is the model client every adapter shares: it gives up on a
	// provider that sends nothing in time (F1-3).
	httpClient *http.Client

	mu         sync.Mutex
	cache      map[string]cached
	discovered map[string]discovery
	inflight   map[string]chan struct{} // discoveries running, by model key
	flavors    map[string]openai.Flavor // discovery API of each server, by base URL
}

type cached struct {
	config ports.ProviderConfig
	llm    ports.LLM
}

// discovery is what a server reported about a model, for a provider
// configuration. A failed discovery holds the defaults until retryAt.
type discovery struct {
	config  ports.ProviderConfig
	caps    ports.Capabilities
	retryAt time.Time // zero: settled
}

// Discovery bounds: the time one discovery may take, and how long a server
// out of reach is left alone before it is asked again.
const (
	DiscoveryTimeout = 5 * time.Second
	DiscoveryRetry   = 30 * time.Second
)

// Option sets up a Catalog.
type Option func(*Catalog)

// WithClock replaces the clock of the discovery retry window.
func WithClock(now func() time.Time) Option {
	return func(c *Catalog) { c.now = now }
}

// New creates a catalog. settings returns the settings in force.
func New(settings func() ports.Settings, secrets ports.Secrets, opts ...Option) *Catalog {
	c := &Catalog{
		settings: settings, secrets: secrets, now: time.Now, httpClient: modelhttp.NewClient(),
		cache: map[string]cached{}, discovered: map[string]discovery{},
		inflight: map[string]chan struct{}{}, flavors: map[string]openai.Flavor{},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

func key(provider, model string) string { return provider + "\x00" + model }

// Discover implements session.Models: it asks an OpenAI-compatible server
// what the model can do, once per provider configuration. An answer
// without capabilities, or without the model, settles on the defaults; a
// server out of reach keeps the defaults and is asked again after
// DiscoveryRetry. Concurrent calls for a model share one discovery, and the
// other models of a server are asked through the API it answered with.
// Anthropic models are declared, never discovered.
func (catalog *Catalog) Discover(ctx context.Context, m session.Model) {
	p, ok := catalog.provider(m.Provider)
	if !ok || p.Kind != "openai" {
		return
	}
	k := key(m.Provider, m.Model)
	catalog.mu.Lock()
	for {
		if d, ok := catalog.discovered[k]; ok && sameServer(d.config, p) && (d.retryAt.IsZero() || catalog.now().Before(d.retryAt)) {
			catalog.mu.Unlock()
			return
		}
		running, busy := catalog.inflight[k]
		if !busy {
			break
		}
		catalog.mu.Unlock()
		select {
		case <-running:
		case <-ctx.Done():
			return
		}
		catalog.mu.Lock()
	}
	done := make(chan struct{})
	catalog.inflight[k] = done
	flavor := catalog.flavors[p.BaseURL]
	catalog.mu.Unlock()
	defer func() {
		catalog.mu.Lock()
		delete(catalog.inflight, k)
		catalog.mu.Unlock()
		close(done)
	}()

	d, answered, ok := catalog.ask(ctx, p, m.Model, flavor)
	if !ok {
		return
	}
	catalog.mu.Lock()
	catalog.discovered[k] = d
	if answered != "" {
		catalog.flavors[p.BaseURL] = answered
	}
	catalog.mu.Unlock()
}

// ask runs one discovery; ok is false when there is nothing to keep (the
// caller gave up).
func (catalog *Catalog) ask(ctx context.Context, p ports.ProviderConfig, model string, flavor openai.Flavor) (discovery, openai.Flavor, bool) {
	a, err := openai.New(catalog.secrets, openai.Config{
		ProviderID: p.ID, BaseURL: p.BaseURL, APIKey: p.APIKey, Model: model, HTTPClient: catalog.httpClient,
	})
	if err != nil {
		return discovery{}, "", false
	}
	probe, cancel := context.WithTimeout(ctx, DiscoveryTimeout)
	defer cancel()
	caps, answered, err := a.DiscoverFlavor(probe, flavor)
	d := discovery{config: p, caps: caps}
	switch {
	case err == nil:
	case errors.Is(err, openai.ErrNotReported), errors.Is(err, openai.ErrModelNotFound):
		d.caps = openai.DefaultCapabilities()
	case ctx.Err() != nil:
		return discovery{}, "", false
	default:
		d.caps, d.retryAt = openai.DefaultCapabilities(), catalog.now().Add(DiscoveryRetry)
	}
	return d, answered, true
}

// capabilities of a model of a provider: declared (Anthropic) or
// discovered (OpenAI-compatible, the defaults until then), then the
// provider's native_attachments setting, when set, replaces the attachment
// kinds.
func (catalog *Catalog) capabilities(p ports.ProviderConfig, model string) ports.Capabilities {
	var caps ports.Capabilities
	if p.Kind == "anthropic" {
		caps = anthropic.ModelCapabilities(model)
	} else {
		caps = openai.DefaultCapabilities()
		catalog.mu.Lock()
		if d, ok := catalog.discovered[key(p.ID, model)]; ok && sameServer(d.config, p) {
			caps = d.caps
		}
		catalog.mu.Unlock()
	}
	if p.NativeAttachments != nil {
		caps.Images = slices.Contains(p.NativeAttachments, ports.AttachmentImage)
		caps.PDF = slices.Contains(p.NativeAttachments, ports.AttachmentPDF)
	}
	return caps
}

// withCapabilities serves a model with the capabilities the catalog knows,
// read at each call: a discovery done after the adapter was built counts.
type withCapabilities struct {
	ports.LLM
	caps func() ports.Capabilities
}

func (w *withCapabilities) Capabilities() ports.Capabilities { return w.caps() }

func (catalog *Catalog) provider(id string) (ports.ProviderConfig, bool) {
	for _, p := range catalog.settings().Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ports.ProviderConfig{}, false
}

// LLM implements session.Models. Adapters are cached per provider and model,
// and rebuilt when the provider's settings change.
func (catalog *Catalog) LLM(providerID, model string) (ports.LLM, error) {
	p, ok := catalog.provider(providerID)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownProvider, providerID)
	}
	k := key(providerID, model)
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	if hit, ok := catalog.cache[k]; ok && sameConfig(hit.config, p) {
		return hit.llm, nil
	}
	inner, err := build(p, model, catalog.secrets, catalog.httpClient)
	if err != nil {
		return nil, err
	}
	llm := &withCapabilities{LLM: retry.Wrap(inner, retry.Config{}), caps: func() ports.Capabilities {
		current, _ := catalog.provider(providerID)
		return catalog.capabilities(current, model)
	}}
	catalog.cache[k] = cached{config: p, llm: llm}
	return llm, nil
}

// sameServer: what a server reports about a model holds while the provider
// points at the same server with the same key.
func sameServer(a, b ports.ProviderConfig) bool {
	return a.Kind == b.Kind && a.BaseURL == b.BaseURL && a.APIKey == b.APIKey
}

func sameConfig(a, b ports.ProviderConfig) bool {
	return a.Kind == b.Kind && a.BaseURL == b.BaseURL && a.APIKey == b.APIKey && a.Local == b.Local &&
		slices.Equal(a.Models, b.Models) && slices.Equal(a.NativeAttachments, b.NativeAttachments)
}

func build(p ports.ProviderConfig, model string, secrets ports.Secrets, client *http.Client) (ports.LLM, error) {
	switch p.Kind {
	case "anthropic":
		a, err := anthropic.New(secrets, anthropic.Config{
			ProviderID: p.ID, APIKey: p.APIKey, Model: model, BaseURL: p.BaseURL, HTTPClient: client,
		})
		if err != nil {
			return nil, fmt.Errorf("catalog: %s: %w", p.ID, err)
		}
		return a, nil
	case "openai":
		a, err := openai.New(secrets, openai.Config{
			ProviderID: p.ID, BaseURL: p.BaseURL, APIKey: p.APIKey, Model: model, HTTPClient: client,
		})
		if err != nil {
			return nil, fmt.Errorf("catalog: %s: %w", p.ID, err)
		}
		return a, nil
	default:
		return nil, fmt.Errorf("catalog: %s: type %q inconnu", p.ID, p.Kind)
	}
}

// Default implements session.Models: the effective default model of the
// settings (see EffectiveDefault).
func (catalog *Catalog) Default() (session.Model, bool) {
	return EffectiveDefault(catalog.settings())
}

// EffectiveDefault is the model a new conversation gets: the default_model
// of the settings ("model", or "provider/model") when it resolves, otherwise
// the first model the user enabled, in the order of the providers, and only
// without any the default Claude model of an Anthropic provider with a key.
// A provider listed before another never wins with a model the user did not
// pick.
func EffectiveDefault(s ports.Settings) (session.Model, bool) {
	if m, ok := Resolve(s, s.DefaultModel); ok {
		return m, true
	}
	for _, p := range s.Providers {
		if len(p.Models) > 0 {
			return session.Model{Provider: p.ID, Model: p.Models[0]}, true
		}
	}
	for _, p := range s.Providers {
		if p.Kind == "anthropic" && p.APIKey != "" {
			return session.Model{Provider: p.ID, Model: anthropic.DefaultModel}, true
		}
	}
	return session.Model{}, false
}

// Resolve finds the provider of a model name: "provider/model" when the
// prefix is a provider id, otherwise the provider that lists the model, or
// the Anthropic provider for a Claude model.
func Resolve(s ports.Settings, name string) (session.Model, bool) {
	if name == "" {
		return session.Model{}, false
	}
	if id, model, ok := strings.Cut(name, "/"); ok {
		for _, p := range s.Providers {
			if p.ID == id {
				return session.Model{Provider: id, Model: model}, true
			}
		}
	}
	for _, p := range s.Providers {
		if slices.Contains(p.Models, name) {
			return session.Model{Provider: p.ID, Model: name}, true
		}
	}
	for _, p := range s.Providers {
		if p.Kind == "anthropic" && strings.HasPrefix(name, "claude") {
			return session.Model{Provider: p.ID, Model: name}, true
		}
	}
	return session.Model{}, false
}

// Available implements session.Models: the models of every provider, in
// the order of the settings.
func (catalog *Catalog) Available() []session.ModelInfo {
	var out []session.ModelInfo
	s := catalog.settings()
	// The default Claude model is offered only when it is the default: an
	// Anthropic provider without ticked models offers nothing otherwise.
	implicit, _ := EffectiveDefault(s)
	for _, p := range s.Providers {
		models := p.Models
		if len(models) == 0 && p.Kind == "anthropic" && implicit == (session.Model{Provider: p.ID, Model: anthropic.DefaultModel}) {
			models = []string{anthropic.DefaultModel}
		}
		for _, m := range models {
			out = append(out, session.ModelInfo{
				Model: session.Model{Provider: p.ID, Model: m}, Local: cost.IsLocal(p), Capabilities: catalog.capabilities(p, m),
			})
		}
	}
	return out
}
