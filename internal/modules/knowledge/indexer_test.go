package knowledge_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

type env struct {
	root     string
	data     string // a protected zone inside the sources
	index    *memIndex
	embedder *embeddertest.Embedder
	sources  []string
	mu       sync.Mutex
	seen     []knowledge.Progress
	ix       *knowledge.Indexer
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	e := &env{root: root, data: filepath.Join(root, "Notes", "Kleia"), index: newMemIndex(),
		embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})}
	e.sources = []string{filepath.Join(root, "Notes"), filepath.Join(root, "plan.txt")}
	write(t, filepath.Join(root, "Notes", "budget.md"), "# Budget\n\nQuarterly budget review.")
	write(t, filepath.Join(root, "Notes", "sub", "trip.txt"), "Trip to Lyon.")
	write(t, filepath.Join(root, "Notes", "photo.png"), "not text")
	write(t, filepath.Join(root, "Notes", ".git", "notes.md"), "hidden")
	write(t, filepath.Join(e.data, "secret.md"), "a protected zone")
	write(t, filepath.Join(root, "plan.txt"), "Plan of the offsite.")
	write(t, filepath.Join(root, "outside.md"), "not a source")
	e.ix = knowledge.New(knowledge.Deps{
		Index:     e.index,
		Embedder:  func() (ports.Embedder, error) { return e.embedder, nil },
		Sources:   func() []scope.FileSource { e.mu.Lock(); defer e.mu.Unlock(); return files(e.sources) },
		Protected: []string{e.data},
		Code: func(err error) errcode.Code {
			if errors.Is(err, ports.ErrEmbeddingUnauthorized) {
				return errcode.KnowledgeEmbedderUnauthorized
			}
			return errcode.KnowledgeEmbedderUnavailable
		},
		Changed: func(p knowledge.Progress) { e.mu.Lock(); e.seen = append(e.seen, p); e.mu.Unlock() },
		Batch:   2,
	})
	return e
}

func (e *env) path(rel string) string { return filepath.Join(e.root, filepath.FromSlash(rel)) }

func TestIndexesOnlyTheTextFilesOfTheSources(t *testing.T) {
	e := newEnv(t)
	if err := e.ix.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{e.path("Notes/budget.md"), e.path("Notes/sub/trip.txt"), e.path("plan.txt")}
	if got := e.index.refs(); !slices.Equal(got, want) {
		t.Fatalf("indexed %v", got)
	}
	if e.index.text(e.path("Notes/budget.md")) != "# Budget\n\nQuarterly budget review." {
		t.Errorf("chunks %q", e.index.text(e.path("Notes/budget.md")))
	}
	p := e.ix.Progress()
	if p.State != knowledge.Idle || p.Files != 3 || p.Done != 3 {
		t.Errorf("progress %+v", p)
	}
	var currents []string
	for _, s := range e.seen {
		if s.Current != "" {
			currents = append(currents, s.Current)
		}
	}
	if !slices.Equal(currents, want) {
		t.Errorf("progress currents %v", currents)
	}
	for _, c := range e.embedder.Calls() {
		if c.Purpose != ports.EmbedDocument || len(c.Texts) > 2 {
			t.Errorf("batch %+v", c)
		}
	}
}

func TestOnlyChangedFilesAreEmbeddedAgain(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.ix.Run(ctx)
	before := e.embedder.Embedded()
	_ = e.ix.Run(ctx)
	if e.embedder.Embedded() != before {
		t.Fatal("unchanged files were embedded again")
	}
	write(t, e.path("plan.txt"), "New plan.")
	_ = e.ix.Run(ctx)
	if n := e.embedder.Embedded() - before; n != 1 {
		t.Fatalf("%d chunks embedded, want 1", n)
	}
	if e.index.text(e.path("plan.txt")) != "New plan." {
		t.Error("the changed file was not indexed again")
	}
}

func TestDeletedFilesAndRemovedSourcesAreForgotten(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.ix.Run(ctx)
	_ = os.Remove(e.path("Notes/sub/trip.txt"))
	e.mu.Lock()
	e.sources = e.sources[:1] // plan.txt removed by the user
	e.mu.Unlock()
	_ = e.ix.Run(ctx)
	if got := e.index.refs(); !slices.Equal(got, []string{e.path("Notes/budget.md")}) {
		t.Fatalf("indexed %v", got)
	}
	// A file that becomes too large is forgotten too.
	write(t, e.path("Notes/budget.md"), strings.Repeat("x", knowledge.DefaultMaxFileSize+1))
	_ = e.ix.Run(ctx)
	if got := e.index.refs(); len(got) != 0 {
		t.Fatalf("indexed %v", got)
	}
	e.mu.Lock()
	e.sources = nil
	e.mu.Unlock()
	if err := e.ix.Run(ctx); err != nil || e.ix.Progress().Files != 0 {
		t.Fatal(err)
	}
}

func TestIndexingResumesWhereItStopped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// The embedder fails on the second file: the first is kept.
	calls := 0
	e.ix = knowledge.New(knowledge.Deps{
		Index: e.index, Sources: func() []scope.FileSource { return files(e.sources) }, Protected: []string{e.data},
		Embedder: func() (ports.Embedder, error) { return failAfter{e.embedder, &calls, 1}, nil },
	})
	if err := e.ix.Run(ctx); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("failing pass: %v", err)
	}
	if p := e.ix.Progress(); p.State != knowledge.Failed || p.Error != errcode.KnowledgeEmbedderUnavailable || p.Done != 1 {
		t.Fatalf("progress %+v", p)
	}
	if got := e.index.refs(); len(got) != 1 {
		t.Fatalf("indexed %v", got)
	}
	// A new indexer, as after a restart, embeds only the files left.
	e2 := knowledge.New(knowledge.Deps{
		Index: e.index, Sources: func() []scope.FileSource { return files(e.sources) }, Protected: []string{e.data},
		Embedder: func() (ports.Embedder, error) { return e.embedder, nil },
	})
	before := e.embedder.Embedded()
	if err := e2.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.embedder.Embedded() - before; n != 2 || len(e.index.refs()) != 3 {
		t.Fatalf("%d embedded, indexed %v", n, e.index.refs())
	}
}

// failAfter fails every Embed after n successful ones.
type failAfter struct {
	*embeddertest.Embedder
	calls *int
	n     int
}

func (f failAfter) Embed(ctx context.Context, p ports.EmbedPurpose, texts []string) ([][]float32, error) {
	*f.calls++
	if *f.calls > f.n {
		return nil, ports.ErrEmbeddingUnavailable
	}
	return f.Embedder.Embed(ctx, p, texts)
}

func TestAChangeOfEmbedderReindexesEverything(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.ix.Run(ctx)
	other := embeddertest.New(ports.EmbeddingModel{ID: "other", Dimensions: 16})
	e.ix = knowledge.New(knowledge.Deps{Index: e.index, Sources: func() []scope.FileSource { return files(e.sources) },
		Protected: []string{e.data}, Embedder: func() (ports.Embedder, error) { return other, nil }})
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if other.Embedded() != 3 || e.index.model.ID != "other" {
		t.Fatalf("embedded %d with %s", other.Embedded(), e.index.model.ID)
	}
}

func TestIndexFailuresAndCancel(t *testing.T) {
	e := newEnv(t)
	e.index.fail = errBroken
	if err := e.ix.Run(context.Background()); !errors.Is(err, errBroken) || e.ix.Progress().State != knowledge.Failed {
		t.Fatalf("broken index: %v", err)
	}
	e.index.fail = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.ix.Run(ctx); !errors.Is(err, context.Canceled) || e.ix.Progress().State != knowledge.Idle {
		t.Fatalf("cancelled: %v %+v", err, e.ix.Progress())
	}
	e.embedder.Fail(ports.ErrEmbeddingUnauthorized)
	if err := e.ix.Run(context.Background()); err == nil || e.ix.Progress().Error != errcode.KnowledgeEmbedderUnauthorized {
		t.Fatalf("unauthorized: %v %+v", err, e.ix.Progress())
	}
}

func TestStartRunsInTheBackgroundAndOnTrigger(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.ix.Start(ctx)
	waitIdle := func(files int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for len(e.index.refs()) != files {
			if time.Now().After(deadline) {
				t.Fatalf("indexed %v, want %d files", e.index.refs(), files)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitIdle(3)
	write(t, e.path("Notes/new.md"), "A new note.")
	e.ix.Trigger()
	e.ix.Trigger() // a second trigger while one is pending is merged
	waitIdle(4)
}

func TestNoEmbedderFailsThePass(t *testing.T) {
	e := newEnv(t)
	e.ix = knowledge.New(knowledge.Deps{Index: e.index, Sources: func() []scope.FileSource { return files(e.sources) },
		Embedder: func() (ports.Embedder, error) { return nil, errBroken }})
	if err := e.ix.Run(context.Background()); !errors.Is(err, errBroken) || e.ix.Progress().State != knowledge.Failed {
		t.Fatalf("%v %+v", err, e.ix.Progress())
	}
}

// blocking is an embedder whose first Embed waits for release, whatever its
// context: the pass's own guard, not the embedder, must drop what it returns.
type blocking struct {
	*embeddertest.Embedder
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blocking) Embed(ctx context.Context, p ports.EmbedPurpose, texts []string) ([][]float32, error) {
	first := false
	b.once.Do(func() { first = true })
	if first {
		close(b.started)
		<-b.release
	}
	return b.Embedder.Embed(ctx, p, texts)
}

func TestASettingsChangeCancelsTheRunningPass(t *testing.T) {
	e := newEnv(t)
	old := &blocking{Embedder: e.embedder, started: make(chan struct{}), release: make(chan struct{})}
	other := embeddertest.New(ports.EmbeddingModel{ID: "other", Dimensions: 16})
	var current ports.Embedder = old
	e.ix = knowledge.New(knowledge.Deps{
		Index: e.index, Protected: []string{e.data},
		Sources:  func() []scope.FileSource { e.mu.Lock(); defer e.mu.Unlock(); return files(e.sources) },
		Embedder: func() (ports.Embedder, error) { e.mu.Lock(); defer e.mu.Unlock(); return current, nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.ix.Start(ctx)
	<-old.started // the pass embeds Notes/budget.md with the old embedder
	e.mu.Lock()
	e.sources = []string{e.path("plan.txt")} // Notes removed by the user
	current = other                          // and a switch of embedder
	e.mu.Unlock()
	e.ix.Trigger()
	callsAtChange := len(old.Calls())
	close(old.release)

	model := func() string { m, _ := e.index.Model(ctx); return m.ID }
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(e.index.refs(), []string{e.path("plan.txt")}) || model() != "other" {
		if time.Now().After(deadline) {
			t.Fatalf("indexed %v with %q", e.index.refs(), model())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The blocked call returns its vectors, but nothing else is sent to the
	// old embedder, and no file of the removed source is stored.
	if n := len(old.Calls()) - callsAtChange; n > 1 {
		t.Errorf("%d calls to the old embedder after the change", n)
	}
	e.index.mu.Lock()
	defer e.index.mu.Unlock()
	for _, ref := range e.index.upserts {
		if ref != e.path("plan.txt") {
			t.Errorf("%s stored after it was removed", ref)
		}
	}
}

// files are file sources of paths, with nothing excluded.
func files(paths []string) []scope.FileSource {
	out := make([]scope.FileSource, 0, len(paths))
	for _, p := range paths {
		out = append(out, scope.FileSource{Root: p})
	}
	return out
}
