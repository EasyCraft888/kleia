package wails

import (
	"sync"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SettingsStore reads and saves the user's settings (yamlconfig.Store).
type SettingsStore interface {
	Current() ports.Settings
	Save(ports.Settings) error
}

// PreferencesService exposes the interface preferences to the frontend.
type PreferencesService struct {
	store SettingsStore
	mu    sync.Mutex
	// shown is the language the interface shows, as the frontend resolved
	// it (the override, otherwise the system language); never saved.
	shown string
}

// NewPreferencesService creates the service.
func NewPreferencesService(store SettingsStore) *PreferencesService {
	return &PreferencesService{store: store}
}

// Language returns the interface language override: "" follows the system
// language, otherwise "en" or "fr".
func (service *PreferencesService) Language() string {
	return service.store.Current().Language
}

// SetLanguage stores the interface language override ("" for the system
// language).
func (service *PreferencesService) SetLanguage(language string) error {
	switch language {
	case "", "en", "fr":
	default:
		return fail(errcode.New(errcode.SettingsUnsupportedLanguage, "language", language))
	}
	settings := service.store.Current()
	settings.Language = language
	if err := service.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	return nil
}

// SetShownLanguage tells the backend the language the interface shows now
// ("en" or "fr"), for what a model writes to the user (the summary of a
// command to confirm, ADR 0070). Anything else is ignored.
func (service *PreferencesService) SetShownLanguage(language string) {
	if language != "en" && language != "fr" {
		return
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	service.shown = language
}

// ShownLanguage is the language the interface shows: as the frontend last
// told it, otherwise the override of the settings, otherwise English.
func (service *PreferencesService) ShownLanguage() string {
	service.mu.Lock()
	shown := service.shown
	service.mu.Unlock()
	if shown != "" {
		return shown
	}
	if language := service.store.Current().Language; language != "" {
		return language
	}
	return "en"
}
