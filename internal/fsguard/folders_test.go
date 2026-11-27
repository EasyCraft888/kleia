package fsguard_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/fsguard"
)

func TestFolder(t *testing.T) {
	home, dirs, _ := layout(t)
	allowed := []string{filepath.Join(home, "docs")}
	got, err := fsguard.Folder(filepath.Join(home, "docs", "x", "..", "y")+string(filepath.Separator), allowed, dirs.Protected())
	if err != nil || got != filepath.Join(home, "docs", "y") {
		t.Fatalf("a folder inside: %q, %v", got, err)
	}
	for path, want := range map[string]error{
		"docs":                          fsguard.ErrRelative,
		"":                              fsguard.ErrRelative,
		filepath.Join(home, "ailleurs"): fsguard.ErrOutside,
		filepath.Join(home, "docs", "..", "ailleurs"): fsguard.ErrOutside,
	} {
		if _, err := fsguard.Folder(path, allowed, dirs.Protected()); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", path, err, want)
		}
	}
	if _, err := fsguard.Folder(dirs.Data, []string{home}, dirs.Protected()); !errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("a protected zone inside an allowed folder: %v", err)
	}
	// A link inside an allowed folder to a folder outside it is outside.
	link := filepath.Join(home, "docs", "out")
	if err := os.Symlink(filepath.Join(home, "ailleurs"), link); err != nil {
		t.Skip("no symbolic links:", err)
	}
	if _, err := fsguard.Folder(link, allowed, nil); !errors.Is(err, fsguard.ErrOutside) {
		t.Errorf("a link to the outside: %v", err)
	}
}

func TestFolderExpandsHome(t *testing.T) {
	userHome, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	got, err := fsguard.Folder("~/Kleia-test-folder", []string{userHome}, nil)
	if err != nil || got != filepath.Join(userHome, "Kleia-test-folder") {
		t.Fatalf("~ expanded: %q, %v", got, err)
	}
}

func TestWithin(t *testing.T) {
	home, _, _ := layout(t)
	docs, elsewhere := filepath.Join(home, "docs"), filepath.Join(home, "ailleurs")
	folders := []string{filepath.Join(docs, "a"), elsewhere, "relative", docs}
	if got := fsguard.Within(folders, []string{docs}); !slices.Equal(got, []string{filepath.Join(docs, "a"), docs}) {
		t.Fatalf("narrowed to %q", got)
	}
	if got := fsguard.Within(folders, nil); got == nil || len(got) != 0 {
		t.Fatalf("no root: %#v", got)
	}
}
