package embedder

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Select returns the embedder of the user's choice: the provider of the
// settings it names (settings.unknown_provider when there is none), or the
// local embedder for an empty choice, until E38-17 removes it (ADR 0057).
func Select(c ports.KnowledgeEmbedder, providers []ports.ProviderConfig, local *Local, secrets ports.Secrets, client *Client) (ports.Embedder, error) {
	if c.Local() {
		return local, nil
	}
	for _, p := range providers {
		if p.ID == c.Provider {
			return NewProvider(ProviderOptions{Provider: p, Model: c.Model, Dimensions: c.Dimensions, Secrets: secrets, Client: client})
		}
	}
	return nil, fmt.Errorf("embedder: provider %s: %w", c.Provider, errcode.New(errcode.SettingsUnknownProvider, "id", c.Provider))
}
