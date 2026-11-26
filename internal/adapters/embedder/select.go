package embedder

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Select returns the embedder of the user's choice (s.Knowledge.Embedder):
// the provider it names (ProviderOf; settings.unknown_provider when there
// is none). With no choice there is no embedder: embedding.not_configured,
// never a hidden default (ADR 0057, E38-17). A choice of the Kleia toolkit
// never falls back to another embedder (ADR 0065).
func Select(s ports.Settings, secrets ports.Secrets, client *Client) (ports.Embedder, error) {
	c := s.Knowledge.Embedder
	if !c.Chosen() {
		return nil, fmt.Errorf("embedder: %w", errcode.New(errcode.EmbeddingNotConfigured))
	}
	p, ok := ProviderOf(s, c.Provider)
	if !ok {
		return nil, fmt.Errorf("embedder: provider %s: %w", c.Provider, errcode.New(errcode.SettingsUnknownProvider, "id", c.Provider))
	}
	return NewProvider(ProviderOptions{Provider: p, Model: ModelOf(c.CapabilityChoice), Dimensions: c.Dimensions, Secrets: secrets, Client: client})
}

// ProviderOf is the provider a choice of the embedding capability names:
// the Kleia toolkit of the settings for ports.KleiaToolkit (ADR 0065: its
// endpoint as a provider, without key), otherwise the provider of the
// settings with that id.
func ProviderOf(s ports.Settings, id string) (ports.ProviderConfig, bool) {
	if id == ports.KleiaToolkit {
		return s.Toolkit.Provider(), true
	}
	for _, p := range s.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ports.ProviderConfig{}, false
}

// ModelOf is the model a choice sends: its own, or the toolkit's model
// (ports.ToolkitEmbeddingModel) when it names the toolkit with none.
func ModelOf(c ports.CapabilityChoice) string {
	if c.Model == "" && c.Provider == ports.KleiaToolkit {
		return ports.ToolkitEmbeddingModel
	}
	return c.Model
}
