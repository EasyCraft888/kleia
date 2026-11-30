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
	path := filepath.Join(t.TempDir(), "skill.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadSourceArchiveWithTopFolder(t *testing.T) {
	path := writeZip(t, map[string]string{
		"weekly/SKILL.md":        "---\nname: weekly\ndescription: d\n---\nx\n",
		"weekly/refs/a.md":       "a",
		"__MACOSX/weekly/._a.md": "junk",
		"weekly/.DS_Store":       "junk",
	})
	files, err := ReadSource(path)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	if got := strings.Join(sorted(paths), ","); got != "SKILL.md,refs/a.md" {
		t.Fatal(got)
	}
}

func sorted(names []string) []string {
	for i := range names {
		for other := i + 1; other < len(names); other++ {
			if names[other] < names[i] {
				names[i], names[other] = names[other], names[i]
			}
		}
	}
	return names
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
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if files, err := ReadSource(directory); err != nil || len(files) != 1 || SourceName(directory) != filepath.Base(directory) {
		t.Fatalf("%v %v", files, err)
	}
}
