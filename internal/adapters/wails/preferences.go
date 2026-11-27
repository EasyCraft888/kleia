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
func (s *PreferencesService) Language() string {
	return s.store.Current().Language
}

// SetLanguage stores the interface language override ("" for the system
// language).
func (s *PreferencesService) SetLanguage(language string) error {
	switch language {
	case "", "en", "fr":
	default:
		return fail(errcode.New(errcode.SettingsUnsupportedLanguage, "language", language))
	}
	settings := s.store.Current()
	settings.Language = language
	if err := s.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	return nil
}

// SetShownLanguage tells the backend the language the interface shows now
// ("en" or "fr"), for what a model writes to the user (the summary of a
// command to confirm, ADR 0070). Anything else is ignored.
func (s *PreferencesService) SetShownLanguage(language string) {
	if language != "en" && language != "fr" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shown = language
}

// ShownLanguage is the language the interface shows: as the frontend last
// told it, otherwise the override of the settings, otherwise English.
func (s *PreferencesService) ShownLanguage() string {
	s.mu.Lock()
	shown := s.shown
	s.mu.Unlock()
	if shown != "" {
		return shown
	}
	if l := s.store.Current().Language; l != "" {
		return l
	}
	return "en"
}
