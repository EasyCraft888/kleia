package appdirs_test

import (
	"os"
	"path/filepath"
	"slices"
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

// The attachments folder is a protected zone of its own.
func TestAttachmentsAreProtected(t *testing.T) {
	d := appdirs.In(filepath.Join(t.TempDir(), appdirs.Name))
	if d.Attachments != filepath.Join(d.Data, "attachments") {
		t.Errorf("attachments in %s", d.Attachments)
	}
	if !slices.Contains(d.Protected(), d.Attachments) {
		t.Errorf("%s not protected: %v", d.Attachments, d.Protected())
	}
}

func TestCompiledWasmIsProtected(t *testing.T) {
	d := appdirs.In(filepath.Join(t.TempDir(), appdirs.Name))
	if !strings.HasPrefix(d.CompiledWasm, d.Data) || !slices.Contains(d.Protected(), d.CompiledWasm) {
		t.Errorf("%s not protected: %v", d.CompiledWasm, d.Protected())
	}
}
