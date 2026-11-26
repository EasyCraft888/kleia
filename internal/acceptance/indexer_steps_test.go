package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Indexer steps (E16-6): the knowledge module's indexer as the composition
// root wires it (real SQLite index, fsguard with the application's
// protected zones, embedder.Code), on files of a temporary folder, with the
// fake embedder.

type indexerWorld struct {
	root    string
	dirs    appdirs.Dirs
	sources []string
	// knowledge, once a scenario makes scopes, replaces sources: the
	// indexer then walks the file sources of every scope (E23-3).
	knowledge *ports.KnowledgeSettings
	index     *sqlite.Knowledge
	embedder  *countingEmbedder
	batch     int
	ix        *knowledge.Indexer
	mu        sync.Mutex
	events    []knowledge.Progress
	before    int // texts embedded before the last pass
	// documents, once a scenario sets the document analysis, gives the
	// indexer its router and its limits on documents (E25-2).
	documents *indexedDocuments
}

// countingEmbedder is the fake embedder that can fail after a number of
// requests (one request per file of one chunk).
type countingEmbedder struct {
	*embeddertest.Embedder
	mu        sync.Mutex
	failAfter int // 0: never
	requests  int
}

func (c *countingEmbedder) Embed(ctx context.Context, p ports.EmbedPurpose, texts []string) ([][]float32, error) {
	c.mu.Lock()
	c.requests++
	fail := c.failAfter > 0 && c.requests > c.failAfter
	c.mu.Unlock()
	if fail {
		return nil, fmt.Errorf("fake: %w", ports.ErrEmbeddingUnavailable)
	}
	return c.Embedder.Embed(ctx, p, texts)
}

var ixw *indexerWorld

func (w *indexerWorld) path(rel string) string { return filepath.Join(w.root, filepath.FromSlash(rel)) }

// settings are the knowledge settings the indexer reads: the scopes of the
// scenario, or the default scope holding the sources the user chose.
// Called with w.mu held.
func (w *indexerWorld) settings() ports.KnowledgeSettings {
	if w.knowledge != nil {
		return *w.knowledge
	}
	return ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{scope.Default(w.sources)}, DefaultScope: scope.DefaultID}
}

func (w *indexerWorld) newIndexer() error {
	deps := knowledge.Deps{
		Index:     w.index,
		Embedder:  func() (ports.Embedder, error) { return w.embedder, nil },
		Sources:   func() []scope.FileSource { w.mu.Lock(); defer w.mu.Unlock(); return scope.FileSources(w.settings()) },
		Protected: w.dirs.Protected(),
		Code:      embedder.Code,
		Changed:   func(p knowledge.Progress) { w.mu.Lock(); w.events = append(w.events, p); w.mu.Unlock() },
		Batch:     w.batch,
	}
	if w.documents != nil {
		if err := w.documents.wire(&deps); err != nil {
			return err
		}
	}
	w.ix = knowledge.New(deps)
	return nil
}

func initIndexer(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		ixw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if ixw != nil {
			if ixw.index != nil {
				_ = ixw.index.Close()
			}
			_ = os.RemoveAll(ixw.root)
		}
		return ctx, nil
	})
	world := func() (*indexerWorld, error) {
		if ixw != nil {
			return ixw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-indexer-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		ixw = &indexerWorld{root: root, dirs: appdirs.In(filepath.Join(root, "Kleia")),
			embedder: &countingEmbedder{Embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 64})}}
		return ixw, nil
	}
	writeFile := func(path, content string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("folder: %w", err)
		}
		return os.WriteFile(path, []byte(strings.ReplaceAll(content, `\n`, "\n")), 0o600)
	}
	pass := func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.index == nil {
			if w.index, err = sqlite.OpenKnowledge(ctx, w.dirs.Knowledge, nil); err != nil {
				return err
			}
		}
		if w.ix == nil {
			if err := w.newIndexer(); err != nil {
				return err
			}
		}
		w.before = w.embedder.Embedded()
		_ = w.ix.Run(ctx) // a failure is in the progress
		return nil
	}

	step(sc, `^the folder "([^"]+)" holds the files:$`, func(folder string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, row := range table.Rows[1:] {
			if err := writeFile(w.path(folder+"/"+row.Cells[0].Value), row.Cells[1].Value); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the file "([^"]+)" (?:now )?holds "([^"]+)"$`, func(file, content string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return writeFile(w.path(file), content)
	})
	step(sc, `^Kleia's data folder is inside "([^"]+)"$`, func(folder string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.dirs = appdirs.In(w.path(folder + "/Kleia"))
		return writeFile(filepath.Join(w.dirs.Data, "private.md"), "Kleia's own data")
	})
	step(sc, `^the user chose the sources "([^"]+)" and "([^"]+)"$`, func(a, b string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.sources = []string{w.path(a), w.path(b)}
		return nil
	})
	step(sc, `^the user chose the source "([^"]+)"$`, func(src string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.sources = []string{w.path(src)}
		return nil
	})
	step(sc, `^the file "([^"]+)" holds bytes that are not UTF-8$`, func(file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(w.path(file)), 0o700); err != nil {
			return fmt.Errorf("folder: %w", err)
		}
		// Latin-1 "café,12": valid text in another encoding, not UTF-8.
		return os.WriteFile(w.path(file), []byte{'c', 'a', 'f', 0xe9, ',', '1', '2'}, 0o600)
	})
	step(sc, `^the embedder takes (\d+) chunks per request$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.batch = n
		// Long files, several chunks each.
		return writeFile(w.path("Notes/long.md"), strings.Repeat(strings.Repeat("word ", 230)+"\n\n", 5))
	})
	step(sc, `^the embedder fails after (\d+) files?$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.embedder.failAfter = n
		return nil
	})
	step(sc, `^the indexer (?:makes|made) a pass$`, pass)
	step(sc, `^Kleia restarts with a working embedder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.index.Close(); err != nil {
			return err
		}
		w.index, w.ix = nil, nil
		w.embedder.failAfter = 0
		return nil
	})
	step(sc, `^the file "([^"]+)" is deleted$`, func(file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return os.Remove(w.path(file))
	})
	step(sc, `^the user removes the source "([^"]+)"$`, func(src string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.sources = slices.DeleteFunc(w.sources, func(s string) bool { return s == w.path(src) })
		return nil
	})

	indexed := func(ctx context.Context, w *indexerWorld) ([]string, error) {
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, s := range sources {
			rel, err := filepath.Rel(w.root, s.Ref)
			if err != nil {
				return nil, fmt.Errorf("ref: %w", err)
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return out, nil
	}
	step(sc, `^the index holds exactly the files:$`, func(ctx context.Context, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		got, err := indexed(ctx, w)
		if err != nil {
			return err
		}
		var want []string
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("indexed %v, want %v", got, want)
		}
		return nil
	})
	step(sc, `^no file of Kleia's data folder is indexed$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		got, err := indexed(ctx, w)
		if err != nil {
			return err
		}
		for _, f := range got {
			if strings.Contains(f, "Kleia/") {
				return fmt.Errorf("%s is indexed", f)
			}
		}
		return nil
	})
	step(sc, `^the indexer reports (\d+) files, (\d+) up to date, idle$`, func(files, done int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if p := w.ix.Progress(); !reflect.DeepEqual(p, knowledge.Progress{State: knowledge.Idle, Files: files, Done: done}) {
			return fmt.Errorf("progress %+v", p)
		}
		return nil
	})
	step(sc, `^the indexer reports a failure with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if p := w.ix.Progress(); p.State != knowledge.Failed || string(p.Error) != code {
			return fmt.Errorf("progress %+v", p)
		}
		return nil
	})
	step(sc, `^every embedding request held at most (\d+) chunks, all documents$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls := w.embedder.Calls()
		if len(calls) == 0 {
			return errors.New("no request")
		}
		several := false
		for _, c := range calls {
			if len(c.Texts) > n || c.Purpose != ports.EmbedDocument {
				return fmt.Errorf("request %s of %d chunks", c.Purpose, len(c.Texts))
			}
			several = several || len(c.Texts) == n
		}
		if !several {
			return errors.New("no request was a full batch")
		}
		return nil
	})
	step(sc, `^only (\d+) chunks? (?:was|were) embedded by this pass$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.embedder.Embedded() - w.before; got != n {
			return fmt.Errorf("%d chunks embedded", got)
		}
		return nil
	})
	search := func(ctx context.Context, w *indexerWorld, q string) ([]ports.KnowledgeHit, error) {
		hits, err := w.index.Search(ctx, ports.KnowledgeQuery{Text: q, Vector: embeddertest.Vector(q, 64)})
		if err != nil {
			return nil, fmt.Errorf("search: %w", err)
		}
		return hits, nil
	}
	step(sc, `^a search of the index for "([^"]+)" finds "([^"]+)" in "([^"]+)"$`, func(ctx context.Context, q, text, file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		hits, err := search(ctx, w, q)
		if err != nil {
			return err
		}
		if len(hits) == 0 || hits[0].Text != text || hits[0].Ref != w.path(file) {
			return fmt.Errorf("hits %+v", hits)
		}
		return nil
	})
	step(sc, `^a search of the index for "([^"]+)" finds nothing from "([^"]+)"$`, func(ctx context.Context, q, file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		hits, err := search(ctx, w, q)
		if err != nil {
			return err
		}
		for _, h := range hits {
			if h.Ref == w.path(file) {
				return fmt.Errorf("%s is still found", file)
			}
		}
		return nil
	})
	step(sc, `^the progress events went from "([^"]+)" to "([^"]+)", naming each file being embedded$`, func(first, last string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		events := append([]knowledge.Progress(nil), w.events...)
		w.mu.Unlock()
		if len(events) < 2 || string(events[0].State) != first || string(events[len(events)-1].State) != last {
			return fmt.Errorf("events %+v", events)
		}
		var named []string
		for _, e := range events {
			if e.Current != "" && !slices.Contains(named, e.Current) {
				named = append(named, e.Current)
			}
		}
		if len(named) != 3 {
			return fmt.Errorf("files named %v", named)
		}
		return nil
	})
	indexedDocumentSteps(sc, world, pass, indexed)
}
