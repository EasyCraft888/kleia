package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// memNotes is an in-memory ports.NoteStore.
type memNotes struct {
	mu       sync.Mutex
	notes    map[string]ports.Note
	next     int
	listErr  error
	getErr   error
	writeErr error
}

func newMemNotes() *memNotes { return &memNotes{notes: map[string]ports.Note{}} }

var day = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

func (m *memNotes) Create(_ context.Context, title, body string, _ ports.ProjectID) (ports.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writeErr != nil {
		return ports.Note{}, m.writeErr
	}
	m.next++
	n := ports.Note{ID: fmt.Sprintf("n%d", m.next), Title: title, Body: body, Created: day, Updated: day.Add(time.Duration(m.next) * time.Hour)}
	m.notes[n.ID] = n
	return n, nil
}

func (m *memNotes) Get(_ context.Context, id string) (ports.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notes[id]
	if !ok || m.getErr != nil {
		return ports.Note{}, errors.Join(ports.ErrNoteNotFound, m.getErr)
	}
	return n, nil
}

func (m *memNotes) Update(_ context.Context, id string, change ports.NoteUpdate) (ports.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notes[id]
	if !ok {
		return ports.Note{}, ports.ErrNoteNotFound
	}
	if change.Body != nil {
		n.Body = *change.Body
	}
	if change.Project != nil {
		n.Project = *change.Project
	}
	n.Updated = n.Updated.Add(time.Minute)
	m.notes[id] = n
	return n, nil
}

func (m *memNotes) List(context.Context, ports.ProjectFilter) ([]ports.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	out := make([]ports.Note, 0, len(m.notes))
	for _, n := range m.notes {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b ports.Note) int { return a.Updated.Compare(b.Updated) })
	return out, nil
}

func (m *memNotes) Search(context.Context, string, ports.ProjectFilter) ([]ports.NoteHit, error) {
	return nil, nil
}

func (m *memNotes) Delete(_ context.Context, id string, _ ports.ProjectFilter) (ports.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notes[id]
	if !ok {
		return ports.Note{}, ports.ErrNoteNotFound
	}
	delete(m.notes, id)
	return n, nil
}

// notesEnv is the env of the files, with the notes as a feed, a source
// while included says so.
type notesEnv struct {
	*env
	notes    *memNotes
	included bool
}

func newNotesEnv(t *testing.T, emb ports.Embedder) *notesEnv {
	t.Helper()
	n := &notesEnv{env: newEnv(t), notes: newMemNotes(), included: true}
	if emb == nil {
		emb = n.embedder
	}
	scopes := func() []ports.KnowledgeScope {
		n.mu.Lock()
		defer n.mu.Unlock()
		s := []ports.KnowledgeScope{{ID: "default"}}
		if n.included {
			s[0].Sources = []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeNote}}
		}
		return s
	}
	n.ix = knowledge.New(knowledge.Deps{
		Index: n.index, Protected: []string{n.data}, Batch: 2,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { n.mu.Lock(); defer n.mu.Unlock(); return files(n.sources) },
		Scopes:   scopes,
		Content:  []ports.KnowledgeFeed{knowledge.Notes(n.notes)},
	})
	return n
}

// note returns the chunks the index holds of a note.
func (m *memIndex) note(id string) []ports.KnowledgeChunk {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: id}]
}

func (m *memIndex) holds(kind string) []string {
	sources, _ := m.Sources(context.Background())
	var out []string
	for _, s := range sources {
		if s.Kind == kind {
			out = append(out, s.Ref)
		}
	}
	return out
}

func TestNotesAreIndexedLikeFiles(t *testing.T) {
	e := newNotesEnv(t, nil)
	ctx := context.Background()
	a, _ := e.notes.Create(ctx, "Call the notary", "Ask about the deed.", "")
	b, _ := e.notes.Create(ctx, "Groceries", "Milk.", "")
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	chunks := e.index.note(a.ID)
	if len(chunks) != 1 || chunks[0].Text != "Call the notary\n\nAsk about the deed." || !chunks[0].Meta.Date.Equal(a.Updated) {
		t.Fatalf("chunks %+v", chunks)
	}
	if p := e.ix.Progress(); p.Files != 5 || p.Done != 5 {
		t.Errorf("progress %+v: 3 files and 2 notes", p)
	}
	sources, _ := e.index.Sources(ctx)
	for _, s := range sources {
		if s.Ref == a.ID && s.Fingerprint != knowledge.Fingerprint("Call the notary\n\nAsk about the deed.") {
			t.Errorf("fingerprint %s", s.Fingerprint)
		}
	}

	// Unchanged: nothing is embedded again; changed: only that note.
	before := e.embedder.Embedded()
	_ = e.ix.Run(ctx)
	if e.embedder.Embedded() != before {
		t.Fatal("unchanged notes were embedded again")
	}
	body := "Buy bread."
	_, _ = e.notes.Update(ctx, b.ID, ports.NoteUpdate{Body: &body})
	_ = e.ix.Run(ctx)
	if n := e.embedder.Embedded() - before; n != 1 || e.index.note(b.ID)[0].Text != "Groceries\n\nBuy bread." {
		t.Fatalf("%d chunks embedded, %+v", n, e.index.note(b.ID))
	}

	// A note no longer listed is forgotten; so is every note once no scope
	// includes them.
	_, _ = e.notes.Delete(ctx, b.ID, ports.AnyProject)
	_ = e.ix.Run(ctx)
	if got := e.index.holds(ports.KnowledgeNote); !slices.Equal(got, []string{a.ID}) {
		t.Fatalf("notes indexed %v", got)
	}
	e.mu.Lock()
	e.included = false
	e.mu.Unlock()
	_ = e.ix.Run(ctx)
	if got := e.index.holds(ports.KnowledgeNote); len(got) != 0 {
		t.Fatalf("notes indexed %v while no scope includes them", got)
	}
	if got := e.index.holds(ports.KnowledgeFile); len(got) != 3 {
		t.Errorf("files indexed %v", got)
	}
}

func TestAContentFeedThatFailsLeavesItsItemsAndThePassGoesOn(t *testing.T) {
	e := newNotesEnv(t, nil)
	ctx := context.Background()
	a, _ := e.notes.Create(ctx, "A", "First.", "")
	_ = e.ix.Run(ctx)
	e.notes.listErr = errBroken
	write(t, e.path("plan.txt"), "New plan.")
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeNote); !slices.Equal(got, []string{a.ID}) {
		t.Fatalf("a feed that cannot list lost its items: %v", got)
	}
	if e.index.text(e.path("plan.txt")) != "New plan." {
		t.Error("the files were not indexed")
	}
	// A note that cannot be read is skipped, the others are indexed.
	e.notes.listErr = nil
	b, _ := e.notes.Create(ctx, "B", "Second.", "")
	e.notes.getErr = errBroken
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeNote); !slices.Equal(got, []string{a.ID}) || e.ix.Progress().Done != 5 {
		t.Fatalf("indexed %v, progress %+v; %s skipped", got, e.ix.Progress(), b.ID)
	}
}

func TestTheIndexFollowsTheNotesWrittenThroughKleia(t *testing.T) {
	e := newNotesEnv(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.ix.Start(ctx)
	notes := knowledge.IndexedNotes(e.notes, e.ix, e.index)
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: notes indexed %v", what, e.index.holds(ports.KnowledgeNote))
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	n, err := notes.Create(ctx, "Call the notary", "Ask about the deed.", "")
	if err != nil {
		t.Fatal(err)
	}
	wait("created", func() bool { return len(e.index.note(n.ID)) == 1 })
	body := "Book the van."
	if _, err := notes.Update(ctx, n.ID, ports.NoteUpdate{Body: &body}); err != nil {
		t.Fatal(err)
	}
	wait("updated", func() bool {
		c := e.index.note(n.ID)
		return len(c) == 1 && c[0].Text == "Call the notary\n\nBook the van."
	})
	if _, err := notes.Delete(ctx, n.ID, ports.AnyProject); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeNote); len(got) != 0 {
		t.Fatalf("a deleted note is still indexed: %v", got)
	}
	// A failed write asks for nothing; a failed delete forgets nothing.
	e.notes.writeErr = errBroken
	if _, err := notes.Create(ctx, "X", "Y.", ""); !errors.Is(err, errBroken) {
		t.Errorf("create: %v", err)
	}
	if _, err := notes.Update(ctx, "gone", ports.NoteUpdate{Body: &body}); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Errorf("update: %v", err)
	}
	if _, err := notes.Delete(ctx, "gone", ports.AnyProject); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Errorf("delete: %v", err)
	}
}

// A note moved to another project leaves the index at once: until a pass
// indexes it again (the embedder may be down), the search of its old
// project does not find it (ADR 0082).
func TestANoteMovedToAnotherProjectLeavesTheIndexAtOnce(t *testing.T) {
	e := newNotesEnv(t, nil)
	ctx := context.Background()
	notes := knowledge.IndexedNotes(e.notes, e.ix, e.index)
	n, _ := e.notes.Create(ctx, "Plumbing quotes", "Three of them.", "")
	if err := e.ix.Run(ctx); err != nil || len(e.index.note(n.ID)) != 1 {
		t.Fatalf("indexed: %v, %v", err, e.index.holds(ports.KnowledgeNote))
	}
	body := "Four of them."
	if _, err := notes.Update(ctx, n.ID, ports.NoteUpdate{Body: &body}); err != nil || len(e.index.note(n.ID)) != 1 {
		t.Fatalf("an edit keeps the chunks until the pass: %v, %v", err, e.index.holds(ports.KnowledgeNote))
	}
	to := ports.ProjectID("wedding")
	if _, err := notes.Update(ctx, n.ID, ports.NoteUpdate{Project: &to}); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeNote); len(got) != 0 {
		t.Fatalf("a moved note is still indexed under its old project: %v", got)
	}
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.index.note(n.ID); len(c) != 1 || c[0].Meta.Project != "wedding" {
		t.Fatalf("indexed again in its project: %+v", c)
	}
}

func TestNudgeLetsTheRunningPassEnd(t *testing.T) {
	emb := &blocking{Embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32}), started: make(chan struct{}), release: make(chan struct{})}
	e := newNotesEnv(t, emb)
	ctx := context.Background()
	notes := knowledge.IndexedNotes(e.notes, e.ix, e.index)
	first, _ := e.notes.Create(ctx, "First", "One.", "")
	done := make(chan error)
	go func() { done <- e.ix.Run(ctx) }()
	<-emb.started // the pass embeds the first note
	if _, err := notes.Create(ctx, "Second", "Two.", ""); err != nil {
		t.Fatal(err)
	}
	close(emb.release)
	// Unlike Trigger, the nudge did not cancel the pass: it stored the
	// first note.
	if err := <-done; err != nil || len(e.index.note(first.ID)) != 1 {
		t.Fatalf("pass: %v, notes indexed %v", err, e.index.holds(ports.KnowledgeNote))
	}
}

func TestANoteDeletedDuringAPassIsNotStoredAgain(t *testing.T) {
	emb := &blocking{Embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32}), started: make(chan struct{}), release: make(chan struct{})}
	e := newNotesEnv(t, emb)
	ctx := context.Background()
	notes := knowledge.IndexedNotes(e.notes, e.ix, e.index)
	n, _ := e.notes.Create(ctx, "Gone soon", "Bye.", "")
	done := make(chan error)
	go func() { done <- e.ix.Run(ctx) }()
	<-emb.started // the pass embeds the note it listed
	if _, err := notes.Delete(ctx, n.ID, ports.AnyProject); err != nil {
		t.Fatal(err)
	}
	close(emb.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeNote); len(got) != 0 {
		t.Fatalf("a note deleted during the pass was stored: %v", got)
	}
}
