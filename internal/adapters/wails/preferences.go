package wails

import (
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
	gated
	store SettingsStore
}

// NewPreferencesService creates the service.
func NewPreferencesService(store SettingsStore) *PreferencesService {
	return &PreferencesService{store: store}
}

// Language returns the interface language override: "" follows the system
// language, otherwise "en" or "fr".
func (s *PreferencesService) Language() (string, error) {
	if err := s.closed(); err != nil {
		return "", err
	}
	return s.store.Current().Language, nil
}

// SetLanguage stores the interface language override ("" for the system
// language).
func (s *PreferencesService) SetLanguage(language string) error {
	if err := s.closed(); err != nil {
		return err
	}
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
