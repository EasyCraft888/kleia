package wails_test

import (
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

func TestLanguagePreference(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	prefs := wails.NewPreferencesService(store)
	if got := prefs.Language(); got != "" {
		t.Fatalf("default language %q, want system (\"\")", got)
	}
	if err := prefs.SetLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	if got := prefs.Language(); got != "fr" {
		t.Fatalf("language %q after override", got)
	}
	if err := prefs.SetLanguage("de"); err == nil {
		t.Error("unsupported language saved")
	}
}
