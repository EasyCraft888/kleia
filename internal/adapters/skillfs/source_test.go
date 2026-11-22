package skillfs

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skill.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, content := range entries {
		e, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadSourceArchiveWithTopFolder(t *testing.T) {
	p := writeZip(t, map[string]string{
		"weekly/SKILL.md":        "---\nname: weekly\ndescription: d\n---\nx\n",
		"weekly/refs/a.md":       "a",
		"__MACOSX/weekly/._a.md": "junk",
		"weekly/.DS_Store":       "junk",
	})
	files, err := ReadSource(p)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if got := strings.Join(sorted(paths), ","); got != "SKILL.md,refs/a.md" {
		t.Fatal(got)
	}
}

func sorted(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}

func TestReadSourceRefusals(t *testing.T) {
	if got := codeOf(second(ReadSource(filepath.Join(t.TempDir(), "none")))); got != "skills.missing_manifest" {
		t.Fatal(got)
	}
	bad := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := codeOf(second(ReadSource(bad))); got != "skills.invalid_file path=bad.zip" {
		t.Fatal(got)
	}
	big := writeZip(t, map[string]string{"SKILL.md": strings.Repeat("x", 300<<10)})
	if got := codeOf(second(ReadSource(big))); !strings.Contains(got, "limit=file") {
		t.Fatal(got)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if files, err := ReadSource(dir); err != nil || len(files) != 1 || SourceName(dir) != filepath.Base(dir) {
		t.Fatalf("%v %v", files, err)
	}
}
