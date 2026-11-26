package fsguard_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/fsguard"
)

// layout: an allowed folder that contains the application's folders.
func layout(t *testing.T) (home string, dirs appdirs.Dirs, g *fsguard.Guard) {
	t.Helper()
	userHome(t)
	home = t.TempDir()
	dirs = appdirs.In(filepath.Join(home, "Library", "Kleia"))
	for _, d := range []string{dirs.Config, dirs.Data, dirs.Plugins, dirs.Journal, filepath.Join(home, "docs"), filepath.Join(home, "ailleurs")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{dirs.ConfigFile(), dirs.Database, filepath.Join(home, "docs", "a.txt"), filepath.Join(home, "ailleurs", "b.txt")} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := fsguard.New([]string{home}, dirs.Protected())
	if err != nil {
		t.Fatal(err)
	}
	return home, dirs, g
}

func TestAllowedPaths(t *testing.T) {
	home, _, g := layout(t)
	for _, p := range []string{
		filepath.Join(home, "docs", "a.txt"),
		filepath.Join(home, "docs", "new", "c.txt"), // creation
		"docs/a.txt", // relative to the allowed folder
		filepath.Join(home, "docs", "..", "docs", "a.txt"),
	} {
		got, err := g.Check(p, fsguard.Write)
		if err != nil {
			t.Errorf("%s refused: %v", p, err)
			continue
		}
		if !filepath.IsAbs(got) || strings.Contains(got, "..") {
			t.Errorf("%s: path not resolved %s", p, got)
		}
	}
}

func TestProtectedZonesInsideAllowedFolder(t *testing.T) {
	home, dirs, g := layout(t)
	for _, p := range []string{
		dirs.ConfigFile(),
		dirs.Database,
		filepath.Join(dirs.Plugins, "docker", "plugin.wasm"),
		filepath.Join(dirs.Journal, "2026-11.log"),
		filepath.Join(home, "docs", "..", "Library", "Kleia", "config.yaml"),
		"Library/Kleia/config.yaml",
	} {
		if _, err := g.Check(p, fsguard.Read); !errors.Is(err, fsguard.ErrProtected) {
			t.Errorf("%s: %v", p, err)
		}
	}
	// Delete or move a folder that contains a protected zone.
	if _, err := g.Check(filepath.Join(home, "Library"), fsguard.Write); !errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("dossier parent: %v", err)
	}
	if _, err := g.Check(filepath.Join(home, "Library"), fsguard.Read); err != nil {
		t.Errorf("listing the parent folder: %v", err)
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if _, err := g.Check(strings.ToUpper(dirs.ConfigFile()), fsguard.Read); err == nil {
			t.Error("different case accepted")
		}
	}
}

func TestSymlinksAreResolved(t *testing.T) {
	home, dirs, _ := layout(t)
	docs := filepath.Join(home, "docs")
	g, err := fsguard.New([]string{docs}, dirs.Protected())
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		"vers-config":   dirs.Config,
		"vers-ailleurs": filepath.Join(home, "ailleurs"),
		"vers-base":     dirs.Database,
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(docs, name)); err != nil {
			t.Skip("liens symboliques indisponibles :", err)
		}
	}
	cases := map[string]error{
		filepath.Join(docs, "vers-config", "config.yaml"): fsguard.ErrProtected,
		filepath.Join(docs, "vers-base"):                  fsguard.ErrProtected,
		filepath.Join(docs, "vers-ailleurs", "b.txt"):     fsguard.ErrOutside,
		filepath.Join(docs, "vers-ailleurs", "neuf.txt"):  fsguard.ErrOutside,
		"../ailleurs/b.txt":                               fsguard.ErrOutside,
		filepath.Join(home, "ailleurs", "b.txt"):          fsguard.ErrOutside,
	}
	for p, want := range cases {
		if _, err := g.Check(p, fsguard.Read); !errors.Is(err, want) {
			t.Errorf("%s: %v, attendu %v", p, err, want)
		}
	}
}

func TestNoAllowedFolder(t *testing.T) {
	userHome(t)
	g, err := fsguard.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Check("/tmp/x", fsguard.Read); !errors.Is(err, fsguard.ErrNoFolder) {
		t.Errorf("%v", err)
	}
}

func TestOutsideProtected(t *testing.T) {
	home, dirs, _ := layout(t)
	got, err := fsguard.OutsideProtected(filepath.Join(home, "docs", "a.txt"), dirs.Protected(), fsguard.Write)
	if err != nil || filepath.Base(got) != "a.txt" {
		t.Errorf("a user file: %q, %v", got, err)
	}
	for _, p := range []string{dirs.Database, dirs.ConfigFile()} {
		if _, err := fsguard.OutsideProtected(p, dirs.Protected(), fsguard.Read); !errors.Is(err, fsguard.ErrProtected) {
			t.Errorf("%s: %v", p, err)
		}
	}
	// A link to a protected file is the protected file.
	link := filepath.Join(home, "docs", "db")
	if err := os.Symlink(dirs.Database, link); err == nil {
		if _, err := fsguard.OutsideProtected(link, dirs.Protected(), fsguard.Read); !errors.Is(err, fsguard.ErrProtected) {
			t.Errorf("link: %v", err)
		}
	}
	if _, err := fsguard.OutsideProtected("", nil, fsguard.Read); err == nil {
		t.Error("an empty path")
	}
}

// Protects tells the zones neither read nor written, wherever they are:
// Kleia's folders given to New and the user's secrets, not the zones only
// written, nor an ordinary path.
func TestProtects(t *testing.T) {
	home, dirs, _ := layout(t)
	outside := t.TempDir()
	conf := filepath.Join(outside, "rclone.conf")
	g, err := fsguard.New([]string{filepath.Join(home, "docs")}, append(dirs.Protected(), conf))
	if err != nil {
		t.Fatal(err)
	}
	user, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		conf:                                 true,
		dirs.ConfigFile():                    true,
		filepath.Join(user, ".ssh", "id"):    true,
		filepath.Join(user, ".gitconfig"):    false,
		filepath.Join(outside, "other.conf"): false,
		filepath.Join(home, "docs", "a.txt"): false,
	} {
		if got := g.Protects(path); got != want {
			t.Errorf("Protects(%s) = %v, want %v", path, got, want)
		}
	}
	if g.Protects("") {
		t.Error("a path that cannot be resolved is reported protected")
	}
}
