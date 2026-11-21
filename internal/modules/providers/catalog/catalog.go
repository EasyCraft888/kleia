// Package catalog builds the LLM ports of the providers configured in the
// settings (Anthropic, OpenAI-compatible: OpenRouter, LM Studio), with
// retries, and resolves the default model.
package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/providers/retry"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrUnknownProvider is returned for a provider absent from the settings.
var ErrUnknownProvider = errors.New("catalog : fournisseur inconnu")

// Catalog implements session.Models from the current settings.
type Catalog struct {
	settings func() ports.Settings
	secrets  ports.Secrets

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	config ports.ProviderConfig
	llm    ports.LLM
}

// New creates a catalog. settings returns the settings in force.
func New(settings func() ports.Settings, secrets ports.Secrets) *Catalog {
	return &Catalog{settings: settings, secrets: secrets, cache: map[string]cached{}}
}

func (c *Catalog) provider(id string) (ports.ProviderConfig, bool) {
	for _, p := range c.settings().Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ports.ProviderConfig{}, false
}

// LLM implements session.Models. Adapters are cached per provider and model,
// and rebuilt when the provider's settings change.
func (c *Catalog) LLM(providerID, model string) (ports.LLM, error) {
	p, ok := c.provider(providerID)
	if !ok {
		return nil, fmt.Errorf("%w : %s", ErrUnknownProvider, providerID)
	}
	key := providerID + "\x00" + model
	c.mu.Lock()
	defer c.mu.Unlock()
	if hit, ok := c.cache[key]; ok && sameConfig(hit.config, p) {
		return hit.llm, nil
	}
	inner, err := build(p, model, c.secrets)
	if err != nil {
		return nil, err
	}
	llm := retry.Wrap(inner, retry.Config{})
	c.cache[key] = cached{config: p, llm: llm}
	return llm, nil
}

func sameConfig(a, b ports.ProviderConfig) bool {
	return a.Kind == b.Kind && a.BaseURL == b.BaseURL && a.APIKey == b.APIKey && a.Local == b.Local && slices.Equal(a.Models, b.Models)
}

func build(p ports.ProviderConfig, model string, secrets ports.Secrets) (ports.LLM, error) {
	switch p.Kind {
	case "anthropic":
		a, err := anthropic.New(secrets, anthropic.Config{APIKey: p.APIKey, Model: model, BaseURL: p.BaseURL})
		if err != nil {
			return nil, fmt.Errorf("catalog : %s : %w", p.ID, err)
		}
		return a, nil
	case "openai":
		a, err := openai.New(secrets, openai.Config{BaseURL: p.BaseURL, APIKey: p.APIKey, Model: model})
		if err != nil {
			return nil, fmt.Errorf("catalog : %s : %w", p.ID, err)
		}
		return a, nil
	default:
		return nil, fmt.Errorf("catalog : %s : type %q inconnu", p.ID, p.Kind)
	}
}

// Default implements session.Models: the default_model of the settings
// ("model", or "provider/model"), otherwise the first model of the first
// provider.
func (c *Catalog) Default() (session.Model, bool) {
	s := c.settings()
	if m, ok := Resolve(s, s.DefaultModel); ok {
		return m, true
	}
	for _, p := range s.Providers {
		if len(p.Models) > 0 {
			return session.Model{Provider: p.ID, Model: p.Models[0]}, true
		}
		if p.Kind == "anthropic" {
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

// Entry is a model offered to the user.
type Entry struct {
	Provider string
	Model    string
	Local    bool
}

// Models lists the models of every provider, in the order of the settings.
func (c *Catalog) Models() []Entry {
	var out []Entry
	for _, p := range c.settings().Providers {
		models := p.Models
		if len(models) == 0 && p.Kind == "anthropic" {
			models = []string{anthropic.DefaultModel}
		}
		for _, m := range models {
			out = append(out, Entry{Provider: p.ID, Model: m, Local: cost.IsLocal(p)})
		}
	}
	return out
}
