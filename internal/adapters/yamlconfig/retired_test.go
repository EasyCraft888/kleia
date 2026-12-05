package yamlconfig

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// The retired routing table of document analysis (E47-10) held the user's
// choice of reader: a table that sent a type to the Kleia toolkit becomes
// the choice of the toolkit; any other leaves no reader. The consents are
// read as they were.
func TestParseCarriesTheDocumentRoutesOverToTheProvider(t *testing.T) {
	consented := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	const consent = "  consented:\n    kleia_toolkit: 2026-11-26T09:00:00Z\n"
	for name, testCase := range map[string]struct {
		yaml      string
		provider  string
		consented bool
	}{
		"a type sent to the toolkit":       {"documents:\n  routes:\n    pdf: [embedded, kleia_toolkit]\n    office: []\n", ports.KleiaToolkit, false},
		"with the consent to the toolkit":  {"documents:\n  routes:\n    image: [kleia_toolkit]\n" + consent, ports.KleiaToolkit, true},
		"a table not naming the toolkit":   {"documents:\n  routes:\n    pdf: [embedded]\n", "", false},
		"an empty table, the consent kept": {"documents:\n  routes:\n    pdf: []\n" + consent, "", true},
		"a table that is no mapping":       {"documents:\n  routes: none\n", "", false},
		"a provider already written":       {"documents:\n  provider: kleia_toolkit\n  routes:\n    pdf: [kleia_toolkit]\n", ports.KleiaToolkit, false},
	} {
		settings, retired, problems := parse([]byte(testCase.yaml))
		if len(problems) > 0 || !slices.Equal(retired, []string{"documents.routes"}) {
			t.Errorf("%s: retired = %v, problems = %v, want the routing table ignored", name, retired, problems)
		}
		got, consentKept := settings.Documents.ConsentedAt[ports.KleiaToolkit]
		if settings.Documents.Provider != testCase.provider || consentKept != testCase.consented || (consentKept && !got.Equal(consented)) {
			t.Errorf("%s: documents %+v, want the provider %q, consented %t", name, settings.Documents, testCase.provider, testCase.consented)
		}
	}
}

// A retired explain_commands becomes the explicit value of the light
// model's command summaries switch, unless the file sets that switch
// (F15-6).
func TestParseCarriesExplainCommandsOverToTheLightModelSwitch(t *testing.T) {
	for name, testCase := range map[string]struct {
		yaml string
		want *bool
	}{
		"turned off":                 {"explain_commands: false\n", new(false)},
		"on, kept explicit":          {"explain_commands: true\n", new(true)},
		"an empty light model":       {"light_model:\nexplain_commands: false\n", new(false)},
		"beside a light model":       {"light_model:\n  titles: true\nexplain_commands: false\n", new(false)},
		"the switch already written": {"light_model:\n  command_summaries: true\nexplain_commands: false\n", new(true)},
	} {
		settings, retired, problems := parse([]byte(testCase.yaml))
		if len(problems) > 0 || !slices.Equal(retired, []string{"explain_commands"}) {
			t.Errorf("%s: retired = %v, problems = %v, want explain_commands ignored", name, retired, problems)
			continue
		}
		got := settings.LightModel.CommandSummaries
		if got == nil || *got != *testCase.want {
			t.Errorf("%s: command summaries %v, want %v", name, got, *testCase.want)
		}
	}
	settings, retired, problems := parse([]byte("explain_commands: [true]\n"))
	if len(problems) > 0 || len(retired) != 1 || settings.LightModel.CommandSummaries != nil {
		t.Errorf("a list: switch %v, retired %v, problems %v, want nothing carried", settings.LightModel.CommandSummaries, retired, problems)
	}
}

func TestDropRetiredWritesTheCommandSummariesSwitchOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, name := range []string{path, path + ".approved"} {
		if err := os.WriteFile(name, []byte("version: 1\nexplain_commands: false\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store := New(path)
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if retired, err := store.DropRetired(); err != nil || !slices.Equal(retired, []string{"explain_commands"}) {
		t.Fatalf("DropRetired = %v, %v", retired, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); strings.Contains(text, "explain_commands") || !strings.Contains(text, "command_summaries: false") {
		t.Fatalf("file %q, want the switch alone", text)
	}
}

// A file written before the built-in ids were reserved (ADR 0099, K-13)
// still loads, outside safe mode, whatever YAML spells the id: the server
// with a reserved id is kept as written (never started: mcpclient), the
// user is told from the decoded servers (ports.ReservedServers), and
// nothing of it leaves the file, even when a retired key rewrites it.
func TestLoadKeepsAServerWithAReservedID(t *testing.T) {
	cases := map[string]struct {
		file    string
		retired []string
	}{
		"plain": {file: `version: 1
mcp:
  servers:
    - id: gh
      transport: stdio
      command: npx
    - id: weather
      transport: stdio
      command: npx
`},
		"merge key": {file: `version: 1
mcp:
  servers:
    - <<: {id: gh}
      transport: stdio
      command: npx
    - id: weather
      transport: stdio
      command: npx
`},
		"alias as id": {file: `version: 1
mcp:
  servers:
    - id: weather
      name: &reserved gh
      transport: stdio
      command: npx
    - id: *reserved
      transport: stdio
      command: npx
`},
		"anchored, with a retired key": {file: `version: 1
explain_commands: false
mcp:
  servers:
    - &base
      id: gh
      transport: stdio
      command: npx
    - <<: *base
      id: weather
`, retired: []string{"explain_commands"}},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			for _, written := range []string{path, path + ".approved"} {
				if err := os.WriteFile(written, []byte(testCase.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			store := New(path)
			settings, err := store.Load(context.Background())
			if err != nil || settings.SafeMode {
				t.Fatalf("Load = %+v, %v: a reserved id must not start safe mode", settings, err)
			}
			if got := ports.ReservedServers(settings.MCPServers); len(settings.MCPServers) != 2 || !slices.Equal(got, []string{"gh"}) {
				t.Fatalf("servers %+v, want gh kept beside weather", settings.MCPServers)
			}
			retired, err := store.DropRetired()
			if err != nil || !slices.Equal(retired, testCase.retired) {
				t.Fatalf("DropRetired = %v, %v, want %v", retired, err, testCase.retired)
			}
			written, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if testCase.retired == nil && string(written) != testCase.file {
				t.Errorf("file %q, want it untouched", written)
			}
			reloaded, problems := Parse(written)
			if len(problems) > 0 || len(reloaded.MCPServers) != 2 || !slices.Equal(ports.ReservedServers(reloaded.MCPServers), []string{"gh"}) {
				t.Errorf("file %q (%v), want gh kept beside weather", written, problems)
			}
		})
	}
}

// The CLI settings came back (ADR 0099): they load and stay.
func TestTheCLISettingsAreNotRetired(t *testing.T) {
	settings, retired, problems := parse([]byte("modules:\n  gh:\n    enabled: true\ncontamination:\n  ignored_sources: [cli]\n"))
	if len(problems) > 0 || len(retired) != 0 || !settings.Modules["gh"].Enabled ||
		!slices.Equal(settings.Contamination.Ignored, []ports.TaintSource{ports.SourceCLI}) {
		t.Errorf("settings %+v, retired %v, problems %v", settings, retired, problems)
	}
}
