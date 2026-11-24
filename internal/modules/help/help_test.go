package help_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/help"
)

const toc = `{"pages": ["index", "validation", "plugins"]}`

const indexEN = "# Welcome to Kleia\n\nKleia is an executive assistant.\n\n## Getting started\n\nPick a provider.\n"

const validationEN = `# Validating actions

Every action goes through your policy.

## Levels

Three levels.

### Ask first

The assistant waits for **your** approval.

` + "```md\n# not a heading\n```" + `

## Refusing

Refuse an action.

## Refusing
`

const validationFR = `# Valider les actions

Chaque action passe par votre politique.

## Niveaux

Trois niveaux.

### Demander d'abord

L'assistante attend votre accord.

## Refuser

Refuser une action.

## Refuser
`

const pluginsEN = "# Plugins\n\nPlugins add tools. The [policy](validation.md) applies.\n"

func guide(t *testing.T) *help.Guide {
	t.Helper()
	g, err := help.Load(fstest.MapFS{
		"docs/user/toc.json":         {Data: []byte(toc)},
		"docs/user/index.md":         {Data: []byte(indexEN)},
		"docs/user/validation.md":    {Data: []byte(validationEN)},
		"docs/user/plugins.md":       {Data: []byte(pluginsEN)},
		"docs/user/fr/index.md":      {Data: []byte("# Bienvenue dans Kleia\n\nKleia est une assistante de direction.\n")},
		"docs/user/fr/validation.md": {Data: []byte(validationFR)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestLoadPagesInOrderWithFallback(t *testing.T) {
	g := guide(t)
	var got []string
	for _, p := range g.Pages("fr-CA") {
		got = append(got, p.Slug+"/"+p.Lang+"/"+p.Title)
	}
	want := "index/fr/Bienvenue dans Kleia, validation/fr/Valider les actions, plugins/en/Plugins"
	if strings.Join(got, ", ") != want {
		t.Fatalf("pages = %v, want %s", got, want)
	}
}

func TestSectionsAndAnchors(t *testing.T) {
	p, err := guide(t).Page("validation", "en")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range p.Sections {
		ids = append(ids, s.ID)
	}
	if got := strings.Join(ids, " "); got != "levels ask-first refusing refusing-1" {
		t.Fatalf("anchors = %s", got)
	}
	levels := p.Sections[0]
	if !strings.Contains(levels.Text, "### Ask first") || strings.Contains(levels.Text, "Refuse an action") {
		t.Fatalf("a section runs to the next heading of its level:\n%s", levels.Text)
	}
	if !strings.Contains(levels.Text, "# not a heading") {
		t.Fatalf("a fenced block stays in its section:\n%s", levels.Text)
	}
}

func TestSectionByEnglishAnchorOnTranslatedPage(t *testing.T) {
	g := guide(t)
	p, err := g.Page("validation", "fr")
	if err != nil {
		t.Fatal(err)
	}
	s, err := g.Section(p, "ask-first")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "demander-d-abord" {
		t.Fatalf("section = %s, want demander-d-abord", s.ID)
	}
	if _, err := g.Section(p, "nope"); !errors.Is(err, help.ErrSectionNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := g.Page("nope", "en"); !errors.Is(err, help.ErrPageNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestSearchIgnoresCaseAndAccents(t *testing.T) {
	hits := guide(t).Search("ACCORD assistante", "fr", 5)
	if len(hits) == 0 {
		t.Fatal("no hit")
	}
	if hits[0].Page != "validation" || hits[0].Section != "demander-d-abord" {
		t.Fatalf("first hit = %+v", hits[0])
	}
	if hits := guide(t).Search("politique", "fr", 5); len(hits) != 1 || hits[0].Section != "" {
		t.Fatalf("the top of a page is searched: %+v", hits)
	}
	if hits := guide(t).Search("valider", "fr", 1); len(hits) != 1 {
		t.Fatalf("limit: %d hits", len(hits))
	}
	if hits := guide(t).Search("  ", "en", 5); hits != nil {
		t.Fatalf("blank query: %+v", hits)
	}
}

func TestSearchSnippet(t *testing.T) {
	long := "# Long\n\n" + strings.Repeat("é", 200) + " needle " + strings.Repeat("à", 200) + "\n"
	g, err := help.Load(fstest.MapFS{
		"docs/user/toc.json": {Data: []byte(`{"pages": ["long"]}`)},
		"docs/user/long.md":  {Data: []byte(long)},
	})
	if err != nil {
		t.Fatal(err)
	}
	hits := g.Search("NEEDLE", "en", 5)
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	s := hits[0].Snippet
	if !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") || !strings.Contains(s, " needle ") {
		t.Fatalf("snippet = %q", s)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"no toc":       {},
		"invalid toc":  {"docs/user/toc.json": {Data: []byte("{")}},
		"missing page": {"docs/user/toc.json": {Data: []byte(toc)}},
	}
	for name, fsys := range cases {
		if _, err := help.Load(fsys); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// The embedded guide loads: every page of toc.json exists in English.
func TestEmbeddedGuide(t *testing.T) {
	g, err := help.Load(kleia.UserGuide)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Pages("en")) == 0 {
		t.Fatal("no page")
	}
	p, err := g.Page("validation", "fr")
	if err != nil || p.Lang != "fr" {
		t.Fatalf("validation in French: %v, %+v", err, p)
	}
}

func run(t *testing.T, h command.Handler, args string) (command.Output, error) {
	t.Helper()
	return h.Run(context.Background(), json.RawMessage(args))
}

func handlers(t *testing.T, lang string) map[string]command.Handler {
	t.Helper()
	out := map[string]command.Handler{}
	for _, h := range help.Handlers(help.Deps{Guide: guide(t), Language: func() string { return lang }}) {
		if h.Effects() != (command.Effects{Impact: command.ReadOnly, Output: command.Trusted}) {
			t.Fatalf("%s is not read-only and trusted", h.Spec().Name)
		}
		out[h.Spec().Name] = h
	}
	return out
}

func TestListTool(t *testing.T) {
	out, err := run(t, handlers(t, "fr")[help.ListName], `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, "validation Valider les actions: niveaux (Niveaux), demander-d-abord") {
		t.Fatalf("text = %s", out.Text)
	}
	var res help.ListResult
	if err := json.Unmarshal(out.Data, &res); err != nil || res.Lang != "fr" || len(res.Pages) != 3 {
		t.Fatalf("data = %s (%v)", out.Data, err)
	}
}

func TestReadTool(t *testing.T) {
	read := handlers(t, "")[help.ReadName]
	if !strings.Contains(read.Spec().Description, "index, validation, plugins") {
		t.Fatalf("description = %s", read.Spec().Description)
	}
	out, err := run(t, read, `{"page": "validation", "section": "ask-first", "lang": "fr"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Text, "User guide, validation#demander-d-abord (fr):") ||
		strings.Contains(out.Text, "Refuser") {
		t.Fatalf("text = %s", out.Text)
	}
	var res help.ReadResult
	if err := json.Unmarshal(out.Data, &res); err != nil ||
		res != (help.ReadResult{Page: "validation", Section: "demander-d-abord", Title: "Demander d'abord", Lang: "fr"}) {
		t.Fatalf("data = %s (%v)", out.Data, err)
	}
	out, err = run(t, read, `{"page": "plugins"}`)
	if err != nil || !strings.Contains(out.Text, "Plugins add tools.") {
		t.Fatalf("whole page: %v, %s", err, out.Text)
	}
	for _, args := range []string{`{"page": "nope"}`, `{"page": "plugins", "section": "nope"}`, `[`} {
		if _, err := run(t, read, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: err = %v", args, err)
		}
	}
}

func TestSearchTool(t *testing.T) {
	search := handlers(t, "en")[help.SearchName]
	out, err := run(t, search, `{"query": "approval", "limit": 99}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Text, "validation#ask-first Ask first: ") {
		t.Fatalf("text = %s", out.Text)
	}
	out, err = run(t, search, `{"query": "zebra"}`)
	if err != nil || !strings.Contains(out.Text, "No section of the user guide matches") {
		t.Fatalf("no hit: %v, %s", err, out.Text)
	}
	var res help.SearchResult
	if err := json.Unmarshal(out.Data, &res); err != nil || res.Hits == nil {
		t.Fatalf("data = %s (%v)", out.Data, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := search.Run(ctx, json.RawMessage(`{"query": "x"}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestDefaultsRunOnTheirOwn(t *testing.T) {
	for _, r := range help.Defaults() {
		if r.Level != "auto" {
			t.Errorf("%s: %s", r.Pattern, r.Level)
		}
	}
}
