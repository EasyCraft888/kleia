package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// ListTimeout bounds the listing of a provider's models.
const ListTimeout = 10 * time.Second

// ListModels asks the server of a provider configuration which models it
// offers, so the user picks them instead of typing their names. The
// configuration need not be saved yet. An error carries its code:
// settings.provider_key_missing, settings.provider_unauthorized or
// settings.provider_unreachable.
func (c *Catalog) ListModels(ctx context.Context, p ports.ProviderConfig) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, ListTimeout)
	defer cancel()
	var (
		models []string
		err    error
	)
	if p.APIKey != "" && c.secrets != nil {
		if key, kerr := c.secrets.Get(ctx, p.APIKey); kerr != nil || key == "" {
			return nil, fmt.Errorf("catalog: %w", errcode.Wrap(errcode.SettingsProviderKeyMissing, kerr, "id", p.ID))
		}
	}
	switch p.Kind {
	case "anthropic":
		var a *anthropic.Adapter
		if a, err = anthropic.New(c.secrets, anthropic.Config{
			ProviderID: p.ID, APIKey: p.APIKey, BaseURL: p.BaseURL, HTTPClient: c.httpClient,
		}); err == nil {
			models, err = a.ListModels(ctx)
		}
	case "openai":
		var a *openai.Adapter
		if a, err = openai.New(c.secrets, openai.Config{
			ProviderID: p.ID, BaseURL: p.BaseURL, APIKey: p.APIKey, HTTPClient: c.httpClient,
		}); err == nil {
			models, err = a.ListModels(ctx)
		}
	default:
		err = fmt.Errorf("catalog: %s: unknown kind %q", p.ID, p.Kind)
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", errcode.Wrap(listCode(p, err), err, "id", p.ID))
	}
	return models, nil
}

// listCode classifies a listing failure.
func listCode(p ports.ProviderConfig, err error) errcode.Code {
	return FailureCode(p, err)
}

// FailureCode classifies a failure of a provider's server, a listing or a
// model call: an Anthropic provider without a key is
// settings.provider_key_missing, an HTTP 401 or 403 of either adapter
// settings.provider_unauthorized, anything else
// settings.provider_unreachable.
func FailureCode(p ports.ProviderConfig, err error) errcode.Code {
	if p.APIKey == "" && p.Kind == "anthropic" {
		return errcode.SettingsProviderKeyMissing
	}
	status := 0
	var openaiErr *openai.StatusError
	var sdkErr *sdk.Error
	switch {
	case errors.As(err, &openaiErr):
		status = openaiErr.Status
	case errors.As(err, &sdkErr):
		status = sdkErr.StatusCode
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return errcode.SettingsProviderUnauthorized
	}
	return errcode.SettingsProviderUnreachable
}
