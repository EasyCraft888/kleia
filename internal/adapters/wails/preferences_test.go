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
	prefs := wails.NewPreferencesService(store)
	if got := noErr(prefs.Language()); got != "" {
		t.Fatalf("default language %q, want system (\"\")", got)
	}
	if err := prefs.SetLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	if got := noErr(prefs.Language()); got != "fr" {
		t.Fatalf("language %q after override", got)
	}
	err := prefs.SetLanguage("de")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnsupportedLanguage || coded.Params["language"] != "de" {
		t.Errorf("unsupported language: %v", err)
	}
}
