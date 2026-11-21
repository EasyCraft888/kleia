package wails

import (
	"fmt"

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
	settings := s.store.Current()
	settings.Language = language
	if err := s.store.Save(settings); err != nil {
		return fmt.Errorf("preferences: %w", err)
	}
	return nil
}
