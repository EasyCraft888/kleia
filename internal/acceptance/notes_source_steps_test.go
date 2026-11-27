package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Notes source steps (E25-3, ADR 0066): Kleia's notes folder (the real
// notesfs adapter, at notesClock), the real SQLite index, the fake
// embedder, and the knowledge module's indexer running in the background as
// cmd/assistant starts it, with the notes feed and the NoteStore
// decorator of notes_source_seam_test.go. The search is the knowledge.search
// tool on the active scope.

// notesRescan is the periodic pass of the scenarios: long enough that only
// a pass Kleia asks for, or one the scenario runs, happens during them.
const notesRescan = time.Hour

type notesSourceWorld struct {
	root     string
	store    *notesfs.Store
	notes    ports.NoteStore // the store as Kleia writes to it
	index    *sqlite.Knowledge
	embedder *embeddertest.Embedder
	ix       *knowledge.Indexer
	stop     context.CancelFunc

	mu       sync.Mutex
	settings ports.KnowledgeSettings
	ids      map[string]string // note title → id
}

var nsw *notesSourceWorld

func (w *notesSourceWorld) scopes() ports.KnowledgeSettings {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.settings
}

func (w *notesSourceWorld) id(title string) (string, error) {
	id, ok := w.ids[title]
	if !ok {
		return "", fmt.Errorf("no note %q was written", title)
	}
	return id, nil
}

// search calls knowledge.search on the active scope, as the model does.
func (w *notesSourceWorld) search(ctx context.Context, query string) ([]knowledge.Result, error) {
	h := knowledge.NewSearch(knowledge.SearchDeps{
		Index:    w.index,
		Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(w.scopes()), nil },
	})
	args, err := json.Marshal(map[string]any{"query": query, "limit": 20})
	if err != nil {
		return nil, err
	}
	out, err := h.Run(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("knowledge.search: %w", err)
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("knowledge.search found nothing: %s", out.Text)
	}
	var data knowledge.Results
	if err := json.Unmarshal(out.Data, &data); err != nil {
		return nil, fmt.Errorf("knowledge.search data: %w", err)
	}
	return data.Results, nil
}

// findsFirst checks that a search for query has the note first, its
// passage holding text.
func (w *notesSourceWorld) findsFirst(ctx context.Context, query, title, text string) error {
	id, err := w.id(title)
	if err != nil {
		return err
	}
	results, err := w.search(ctx, query)
	if err != nil {
		return err
	}
	if len(results) == 0 || results[0].Kind != ports.KnowledgeNote || results[0].Source != id ||
		!strings.Contains(results[0].Text, text) {
		return fmt.Errorf("a search for %q finds %+v, not the note %s (%s) first reading %q", query, results, title, id, text)
	}
	return nil
}

// holds tells whether the index holds the note.
func (w *notesSourceWorld) holds(ctx context.Context, id string) (bool, error) {
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return false, err
	}
	for _, s := range sources {
		if s.Kind == ports.KnowledgeNote && s.Ref == id {
			return true, nil
		}
	}
	return false, nil
}

// settle retries check until it passes or the settle limit is reached: a
// pass Kleia asked for runs in the background.
func settle(check func() error) error {
	deadline := time.Now().Add(settleLimit)
	for {
		err := check()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func initNotesSource(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		nsw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if nsw == nil {
			return ctx, nil
		}
		if nsw.stop != nil {
			nsw.stop()
			// A pass on a cancelled context waits for the running one, then
			// stops at once: the index is no longer used when it closes.
			done, cancel := context.WithCancel(ctx)
			cancel()
			_ = nsw.ix.Run(done)
		}
		if nsw.index != nil {
			_ = nsw.index.Close()
		}
		_ = os.RemoveAll(nsw.root)
		return ctx, nil
	})
	world := func() (*notesSourceWorld, error) {
		if nsw != nil {
			return nsw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-notes-source-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		app := appdirs.In(filepath.Join(root, appdirs.Name))
		nsw = &notesSourceWorld{
			root: root,
			store: notesfs.New(notesfs.Deps{
				Dir:    filepath.Join(app.Data, notesfs.FolderName),
				Now:    func() time.Time { return notesClock },
				Random: &counter{},
			}),
			embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 64}),
			ids:      map[string]string{},
		}
		return nsw, nil
	}
	running := func() (*notesSourceWorld, error) {
		w, err := world()
		if err != nil {
			return nil, err
		}
		if w.ix == nil {
			return nil, errors.New("Kleia is not indexing: the Background starts it")
		}
		return w, nil
	}

	step(sc, `^the scope "([^"]+)" includes the notes$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		id := strings.ToLower(name)
		if name == scope.DefaultName {
			id = scope.DefaultID
		}
		w.settings = ports.KnowledgeSettings{
			Scopes:       []ports.KnowledgeScope{{ID: id, Name: name, Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeNote}}}},
			DefaultScope: id,
		}
		return scope.Validate(w.settings)
	})
	step(sc, `^Kleia indexes in the background, with a periodic pass every hour$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		app := appdirs.In(filepath.Join(w.root, appdirs.Name))
		if w.index, err = sqlite.OpenKnowledge(ctx, app.Knowledge, nil); err != nil {
			return err
		}
		w.ix = knowledge.New(withNotesSource(knowledge.Deps{
			Index:     w.index,
			Embedder:  func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:   func() []scope.FileSource { return scope.FileSources(w.scopes()) },
			Protected: app.Protected(),
			Rescan:    notesRescan,
		}, w.store, w.scopes))
		w.notes = throughKleia(w.store, w.ix, w.index)
		run, stop := context.WithCancel(context.WithoutCancel(ctx))
		w.stop = stop
		w.ix.Start(run)
		return nil
	})
	step(sc, `^the note "([^"]+)" reading "([^"]+)" is indexed$`, func(ctx context.Context, title, body string) error {
		w, err := running()
		if err != nil {
			return err
		}
		n, err := w.notes.Create(ctx, title, body, "")
		if err != nil {
			return fmt.Errorf("writing the note: %w", err)
		}
		w.ids[title] = n.ID
		if err := w.ix.Run(ctx); err != nil {
			return fmt.Errorf("the pass failed: %w", err)
		}
		held, err := w.holds(ctx, n.ID)
		if err != nil {
			return err
		}
		if !held {
			return fmt.Errorf("the note %q (%s) is not indexed after a pass", title, n.ID)
		}
		return nil
	})
	step(sc, `^the user creates the note "([^"]+)" reading "([^"]+)"$`, func(ctx context.Context, title, body string) error {
		w, err := running()
		if err != nil {
			return err
		}
		n, err := w.notes.Create(ctx, title, body, "")
		if err != nil {
			return fmt.Errorf("writing the note: %w", err)
		}
		w.ids[title] = n.ID
		return nil
	})
	step(sc, `^the user replaces the body of the note "([^"]+)" with "([^"]+)"$`, func(ctx context.Context, title, body string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		if _, err := w.notes.Update(ctx, id, ports.NoteUpdate{Body: &body}); err != nil {
			return fmt.Errorf("updating the note: %w", err)
		}
		return nil
	})
	step(sc, `^the user deletes the note "([^"]+)"$`, func(ctx context.Context, title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		if _, err := w.notes.Delete(ctx, id, ports.AnyProject); err != nil {
			return fmt.Errorf("deleting the note: %w", err)
		}
		return nil
	})
	step(sc, `^the user replaces "([^"]+)" with "([^"]+)" by hand in the file of the note "([^"]+)"$`, func(old, repl, title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		dir := filepath.Join(appdirs.In(filepath.Join(w.root, appdirs.Name)).Data, notesfs.FolderName)
		files, err := filepath.Glob(filepath.Join(dir, "*.md"))
		if err != nil {
			return err
		}
		for _, f := range files {
			data, err := os.ReadFile(f) //nolint:gosec // a file of the scenario's notes folder
			if err != nil {
				return err
			}
			if !strings.Contains(string(data), "id: "+id+"\n") {
				continue
			}
			if !strings.Contains(string(data), old) {
				return fmt.Errorf("the file of the note %q does not hold %q", title, old)
			}
			return os.WriteFile(f, []byte(strings.Replace(string(data), old, repl, 1)), 0o600)
		}
		return fmt.Errorf("no file holds the note %q (%s)", title, id)
	})
	step(sc, `^the periodic pass runs$`, func(ctx context.Context) error {
		w, err := running()
		if err != nil {
			return err
		}
		if err := w.ix.Run(ctx); err != nil {
			return fmt.Errorf("the pass failed: %w", err)
		}
		return nil
	})

	step(sc, `^a knowledge search for "([^"]+)" finds first the note "([^"]+)", its passage reading "([^"]+)"$`,
		func(ctx context.Context, query, title, text string) error {
			w, err := running()
			if err != nil {
				return err
			}
			// A write through Kleia asked for a pass: it runs in the
			// background, the periodic one being an hour away.
			return settle(func() error { return w.findsFirst(ctx, query, title, text) })
		})
	step(sc, `^no passage of the note "([^"]+)" reads "([^"]+)"$`, func(ctx context.Context, title, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		results, err := w.search(ctx, text)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Kind == ports.KnowledgeNote && r.Source == id && strings.Contains(r.Text, text) {
				return fmt.Errorf("the note %q still reads %q in the index", title, text)
			}
		}
		return nil
	})
	step(sc, `^the index holds nothing of the note "([^"]+)", without waiting for a pass$`, func(ctx context.Context, title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		held, err := w.holds(ctx, id)
		if err != nil {
			return err
		}
		if held {
			return fmt.Errorf("the note %q (%s) is still indexed", title, id)
		}
		return nil
	})
}
