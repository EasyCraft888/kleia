package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// ListTimeout bounds the listing of a provider's models.
const ListTimeout = 10 * time.Second

// ListModels asks the server of a provider configuration which models it
// offers, so the user picks them instead of typing their names; it is the
// connection test of the provider (F1-4): no model is asked, no token
// spent. The configuration need not be saved yet. A failure is a
// *ports.ModelError naming the provider, its cause one of the
// ports.ErrModel* sentinels when known (a missing or refused key, a server
// out of reach or silent, a wrong address); a cancellation is returned as
// is.
func (catalog *Catalog) ListModels(ctx context.Context, provider ports.ProviderConfig) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, ListTimeout)
	defer cancel()
	if provider.APIKey != "" && catalog.secrets != nil {
		if key, keyError := catalog.secrets.Get(ctx, provider.APIKey); keyError != nil || key == "" {
			if keyError == nil {
				keyError = errors.New("empty key")
			}
			return nil, listError(provider, fmt.Errorf("%w: %w", ports.ErrModelUnauthorized, keyError))
		}
	}
	var (
		models []string
		err    error
	)
	switch provider.Kind {
	case "anthropic":
		if provider.APIKey == "" {
			return nil, listError(provider, fmt.Errorf("%w: no key", ports.ErrModelUnauthorized))
		}
		var adapter *anthropic.Adapter
		if adapter, err = anthropic.New(catalog.secrets, anthropic.Config{
			ProviderID: provider.ID, APIKey: provider.APIKey, BaseURL: provider.BaseURL, HTTPClient: catalog.httpClient,
		}); err == nil {
			models, err = adapter.ListModels(ctx)
		}
	case "openai":
		var adapter *openai.Adapter
		if adapter, err = openai.New(catalog.secrets, openai.Config{
			ProviderID: provider.ID, BaseURL: provider.BaseURL, APIKey: provider.APIKey, HTTPClient: catalog.httpClient,
		}); err == nil {
			models, err = adapter.ListModels(ctx)
		}
	default:
		err = fmt.Errorf("unknown kind %q", provider.Kind)
	}
	if err != nil {
		return nil, listError(provider, err)
	}
	return models, nil
}

// listError names the provider of a listing failure, unless an adapter
// already did; a cancellation stays as is.
func listError(provider ports.ProviderConfig, err error) error {
	var named *ports.ModelError
	if errors.Is(err, context.Canceled) || errors.As(err, &named) {
		return fmt.Errorf("catalog: %w", err)
	}
	return fmt.Errorf("catalog: %w", &ports.ModelError{Provider: provider.ID, Err: err})
}
