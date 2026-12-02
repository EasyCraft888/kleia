package yamlconfig

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// retire makes the loader ignore these keys for the time of a test.
func retire(t *testing.T, retired ...retirement) {
	t.Helper()
	before := retirements
	retirements = append(slices.Clone(before), retired...)
	t.Cleanup(func() { retirements = before })
}

const withRetiredKeys = `default_model: claude-opus-5-5
old_section:
  anything: [1, 2]
language: fr
knowledge:
  store:
    kind: old_store
contamination:
  ignored_sources: [old_source, web_search]
`

func TestParseIgnoresRetiredKeysAndValues(t *testing.T) {
	retire(t,
		retirement{path: []string{"old_section"}},
		retirement{path: []string{"knowledge", "store", "kind"}, value: "old_store"},
		retirement{path: []string{"contamination", "ignored_sources"}, value: "old_source"},
		retirement{path: []string{"never_written"}},
	)
	settings, retired, problems := parse([]byte(withRetiredKeys))
	if len(problems) > 0 {
		t.Fatalf("problems = %v", problems)
	}
	want := []string{"old_section", "knowledge.store.kind: old_store", "contamination.ignored_sources: old_source"}
	if !slices.Equal(retired, want) {
		t.Errorf("retired = %v, want %v", retired, want)
	}
	if settings.DefaultModel != "claude-opus-5-5" || settings.Language != "fr" {
		t.Errorf("the rest of the file is lost: %+v", settings)
	}
	if got := settings.Contamination.Ignored; len(got) != 1 || got[0] != ports.SourceWebSearch {
		t.Errorf("ignored sources = %v, want the one still read", got)
	}
}

func TestParseKeepsAValueThatIsNotRetired(t *testing.T) {
	retire(t, retirement{path: []string{"language"}, value: "de"})
	settings, retired, problems := parse([]byte("language: fr\n"))
	if len(problems) > 0 || len(retired) != 0 || settings.Language != "fr" {
		t.Errorf("settings = %+v, retired = %v, problems = %v", settings, retired, problems)
	}
}

func TestParseStillRefusesAnUnknownKey(t *testing.T) {
	retire(t, retirement{path: []string{"old_section"}})
	_, _, problems := parse([]byte("old_section: {}\nunknown_section: {}\n"))
	if len(problems) != 1 || !strings.Contains(problems[0], "unknown_section") {
		t.Errorf("problems = %v, want the unknown key alone", problems)
	}
}

func TestAFileWithoutRetiredKeysIsReadAsItIs(t *testing.T) {
	retire(t, retirement{path: []string{"old_section"}})
	data := []byte("# a comment\nlanguage:   fr\n")
	if cleaned, retired := withoutRetired(data); string(cleaned) != string(data) || retired != nil {
		t.Errorf("cleaned = %q, retired = %v", cleaned, retired)
	}
}

func TestDropRetiredRewritesTheFileOnce(t *testing.T) {
	retire(t, retirement{path: []string{"old_section"}})
	path := filepath.Join(t.TempDir(), "config.yaml")
	old := []byte("language: fr\nold_section:\n  anything: true\n")
	for _, name := range []string{path, path + ".approved"} {
		if err := os.WriteFile(name, old, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store := New(path)
	settings, err := store.Load(context.Background())
	if err != nil || settings.SafeMode || settings.Language != "fr" {
		t.Fatalf("Load = %+v, %v: a retired key must not start safe mode", settings, err)
	}
	retired, err := store.DropRetired()
	if err != nil || !slices.Equal(retired, []string{"old_section"}) {
		t.Fatalf("DropRetired = %v, %v", retired, err)
	}
	for _, name := range []string{path, path + ".approved"} {
		written, err := os.ReadFile(name)
		if err != nil || strings.Contains(string(written), "old_section") || !strings.Contains(string(written), "language: fr") {
			t.Errorf("%s = %q, %v", filepath.Base(name), written, err)
		}
	}
	if again, err := store.DropRetired(); err != nil || again != nil {
		t.Errorf("second DropRetired = %v, %v", again, err)
	}
	restarted := New(path)
	if _, err := restarted.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again, err := restarted.DropRetired(); err != nil || again != nil {
		t.Errorf("after a restart, DropRetired = %v, %v", again, err)
	}
}

func TestDropRetiredWaitsForAPendingChange(t *testing.T) {
	retire(t, retirement{path: []string{"old_section"}})
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path+".approved", []byte("old_section: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old_section: {}\nlanguage: fr\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := New(path)
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if retired, err := store.DropRetired(); err != nil || retired != nil {
		t.Errorf("DropRetired = %v, %v, want nothing while a change is pending", retired, err)
	}
	if written, _ := os.ReadFile(path); !strings.Contains(string(written), "old_section") {
		t.Errorf("the user's pending file was rewritten: %q", written)
	}
}
