package wails_test

import (
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
)

func TestLanguagePreference(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	preferences := wails.NewPreferencesService(store)
	if got := preferences.Language(); got != "" {
		t.Fatalf("default language %q, want system (\"\")", got)
	}
	if err := preferences.SetLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	if got := preferences.Language(); got != "fr" {
		t.Fatalf("language %q after override", got)
	}
	err := preferences.SetLanguage("de")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnsupportedLanguage || coded.Params["language"] != "de" {
		t.Errorf("unsupported language: %v", err)
	}
}

func TestShownLanguage(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	preferences := wails.NewPreferencesService(store)
	if got := preferences.ShownLanguage(); got != "en" {
		t.Fatalf("shown %q before anything, want en", got)
	}
	if err := preferences.SetLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	if got := preferences.ShownLanguage(); got != "fr" {
		t.Fatalf("shown %q, want the override", got)
	}
	preferences.SetShownLanguage("en")
	preferences.SetShownLanguage("de") // ignored
	if got := preferences.ShownLanguage(); got != "en" {
		t.Fatalf("shown %q, want what the interface said", got)
	}
}
