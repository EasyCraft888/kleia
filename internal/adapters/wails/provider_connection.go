package wails

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// TestProvider tests the connection to a provider (F1-4): its server is
// asked which models it offers, no model is asked anything, so no token is
// spent. A provider not enabled yet is asked at its known address. A failed
// listing is a result, with its model.* code and the provider, never an
// error: an unknown provider (settings.unknown_provider) is the only one,
// a cancellation aside. The result is kept for the session.
func (service *SettingsService) TestProvider(ctx context.Context, id string) (ProviderTestView, error) {
	// The generation is read before the address: a change saved in between
	// then discards this result instead of filing it under the new address.
	generation := service.checks.generationOf(id)
	settings := service.store.Current()
	provider, err := service.provider(&settings, id)
	if err != nil {
		return ProviderTestView{}, err
	}
	return service.test(ctx, *provider, generation)
}

// test lists the models of a provider and records the result, unless the
// provider's address or key changed since generation, read by the caller
// before it read the provider. service.mu is not held: the listing may take
// its whole timeout.
func (service *SettingsService) test(ctx context.Context, provider ports.ProviderConfig, generation uint64) (ProviderTestView, error) {
	var (
		models  []string
		listing error
	)
	if service.lister == nil {
		listing = &ports.ModelError{Provider: provider.ID, Err: ports.ErrModelUnreachable}
	} else {
		models, listing = service.lister.ListModels(ctx, provider)
	}
	if errors.Is(listing, context.Canceled) {
		return ProviderTestView{}, fail(listing)
	}
	check := providerCheck{at: time.Now(), models: models}
	if listing != nil {
		check.models = nil
		check.failure = payload(listing)
	}
	service.checks.record(provider.ID, generation, check)
	return testView(provider, check), nil
}

// testView is the view of a provider's test. A listing that lacks one of
// the provider's ticked models fails with model.not_found: derived when
// read, never recorded, so unticking it passes with no new request.
func testView(provider ports.ProviderConfig, check providerCheck) ProviderTestView {
	view := ProviderTestView{
		OK: check.failure == nil, TestedAt: check.at.UTC().Format(time.RFC3339),
		Models: slices.Clone(check.models), Error: check.failure,
	}
	if check.failure != nil {
		return view
	}
	for _, model := range provider.Models {
		if !slices.Contains(check.models, model) {
			view.OK = false
			view.Error = payload(&ports.ModelError{Provider: provider.ID, Err: fmt.Errorf("%w: %s", ports.ErrModelNotFound, model)})
			break
		}
	}
	return view
}

// RemoveProviderKey deletes a provider's API key from the system keychain
// (F1-4). The configuration keeps the key's reference and the ticked
// models; the provider's last test is dropped. A key already gone is no
// error.
func (service *SettingsService) RemoveProviderKey(ctx context.Context, id string) error {
	settings := service.store.Current()
	provider, err := service.provider(&settings, id)
	if err != nil {
		return err
	}
	if provider.APIKey == "" {
		return nil
	}
	if service.secrets == nil {
		return fail(errcode.New(errcode.SettingsKeychainUnavailable))
	}
	if err := service.secrets.Delete(ctx, provider.APIKey); err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
		return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	service.checks.forget(id)
	return nil
}
