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
		t.Errorf("file = %s", d.ConfigFile())
	}
	for _, p := range d.Protected() {
		if !strings.HasPrefix(p, filepath.Join(base, "Kleia")) {
			t.Errorf("%s outside the application folder", p)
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

// The knowledge index and the models live in the data folder and are
// protected zones.
func TestKnowledgeAndModelsAreProtected(t *testing.T) {
	d := appdirs.In(filepath.FromSlash("/root/Kleia"))
	if d.Knowledge != filepath.FromSlash("/root/Kleia/data/knowledge.db") || d.Models != filepath.FromSlash("/root/Kleia/data/models") {
		t.Fatalf("knowledge %s, models %s", d.Knowledge, d.Models)
	}
	protected := strings.Join(d.Protected(), "\n")
	for _, p := range []string{d.Knowledge, d.Models} {
		if !strings.Contains(protected, p) {
			t.Errorf("%s is not protected", p)
		}
	}
}

// The sandbox's scratch folders live in the data folder and are a protected
// zone (ADR 0041).
func TestSandboxIsProtected(t *testing.T) {
	d := appdirs.In(filepath.FromSlash("/root/Kleia"))
	if d.Sandbox != filepath.FromSlash("/root/Kleia/data/sandbox") {
		t.Fatalf("sandbox in %s", d.Sandbox)
	}
	if !slices.Contains(d.Protected(), d.Sandbox) {
		t.Errorf("%s not protected: %v", d.Sandbox, d.Protected())
	}
}
