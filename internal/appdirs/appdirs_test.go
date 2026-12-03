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

// The installation id lives in the data folder and is a protected zone.
func TestInstallationIsProtected(t *testing.T) {
	d := appdirs.In(filepath.FromSlash("/root/Kleia"))
	if d.Installation != filepath.FromSlash("/root/Kleia/data/installation-id") {
		t.Fatalf("installation %s", d.Installation)
	}
	if !slices.Contains(d.Protected(), d.Installation) {
		t.Errorf("%s is not protected", d.Installation)
	}
}

// The outgoing folder of the mail apps' attachments lives in the data
// folder and is a protected zone of its own (ADR 0085).
func TestOutgoingIsProtected(t *testing.T) {
	d := appdirs.In(filepath.FromSlash("/root/Kleia"))
	if d.Outgoing != filepath.FromSlash("/root/Kleia/data/outgoing") {
		t.Fatalf("outgoing in %s", d.Outgoing)
	}
	if !slices.Contains(d.Protected(), d.Outgoing) {
		t.Errorf("%s not protected: %v", d.Outgoing, d.Protected())
	}
}

func TestArtifactsFolder(t *testing.T) {
	home := t.TempDir() // absolute on every platform
	none := func(string) string { return "" }
	xdg := func(value string) func(string) string {
		return func(name string) string {
			if name == "XDG_DOCUMENTS_DIR" {
				return value
			}
			return ""
		}
	}
	documents := filepath.Join(home, "Documents", appdirs.Name)
	cases := []struct {
		goos   string
		getenv func(string) string
		want   string
	}{
		{"darwin", none, documents},
		{"windows", none, documents},
		{"linux", none, documents},
		{"linux", xdg(filepath.Join(home, "data", "Dokumente")), filepath.Join(home, "data", "Dokumente", appdirs.Name)},
		{"linux", xdg(`"$HOME/Dokumente"`), filepath.Join(home, "Dokumente", appdirs.Name)},
		{"linux", xdg("relative"), documents},
		// XDG is Linux's only.
		{"darwin", xdg(filepath.Join(home, "data", "Dokumente")), documents},
	}
	for _, test := range cases {
		if got := appdirs.ArtifactsFolderFor(test.goos, home, test.getenv); got != test.want {
			t.Errorf("%s: %q, want %q", test.goos, got, test.want)
		}
	}
	if folder := appdirs.ArtifactsFolder(); folder != "" && filepath.Base(folder) != appdirs.Name {
		t.Errorf("default %q", folder)
	}
}
