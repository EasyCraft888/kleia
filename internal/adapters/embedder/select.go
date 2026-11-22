package embedder

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Choice is the embedder the user chose. The zero Choice is the local
// embedder: it needs no configuration.
type Choice struct {
	// Provider is the id of a provider of the settings; empty is local.
	Provider string
	// Model and Dimensions name the provider's embedding model.
	Model      string
	Dimensions int
}

// Local tells whether the choice is the local embedder.
func (c Choice) Local() bool { return c.Provider == "" }

// Select returns the embedder of a choice: local, or the provider of the
// settings it names (settings.unknown_provider when there is none).
func Select(c Choice, providers []ports.ProviderConfig, local *Local, secrets ports.Secrets, client *Client) (ports.Embedder, error) {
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
