package appdirs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/appdirs"
)

func TestDefaultUnderUserConfigDir(t *testing.T) {
	base, err := os.UserConfigDir()
	if err != nil {
		t.Skip(err)
	}
	d, err := appdirs.Default()
	if err != nil {
		t.Fatal(err)
	}
	if d.ConfigFile() != filepath.Join(base, "Kleia", "config.yaml") {
		t.Errorf("fichier = %s", d.ConfigFile())
	}
	for _, p := range d.Protected() {
		if !strings.HasPrefix(p, filepath.Join(base, "Kleia")) {
			t.Errorf("%s hors du dossier de l'application", p)
		}
	}
}
