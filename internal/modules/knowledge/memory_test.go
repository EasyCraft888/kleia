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
)

// memMemories is an in-memory ports.MemoryStore.
type memMemories struct {
	mu       sync.Mutex
	all      []ports.Memory
	next     int
	listErr  error
	writeErr error
}

func (m *memMemories) SaveMemory(_ context.Context, mem ports.Memory) (ports.MemoryID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writeErr != nil {
		return "", m.writeErr
	}
	m.next++
	mem.ID = ports.MemoryID(fmt.Sprint(m.next))
	m.all = append(m.all, mem)
	return mem.ID, nil
}

func (m *memMemories) SearchMemories(context.Context, string, int, ports.ProjectFilter) ([]ports.Memory, error) {
	return nil, nil
}

func (m *memMemories) ListMemories(context.Context, ports.ProjectFilter) ([]ports.Memory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	return slices.Clone(m.all), nil
}

func (m *memMemories) DeleteMemory(_ context.Context, id ports.MemoryID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.all, func(mem ports.Memory) bool { return mem.ID == id })
	if i < 0 {
		return ports.ErrMemoryNotFound
	}
	m.all = slices.Delete(m.all, i, i+1)
	return nil
}

func (m *memMemories) MoveMemory(_ context.Context, id ports.MemoryID, project ports.ProjectID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.all, func(mem ports.Memory) bool { return mem.ID == id })
	if i < 0 {
		return ports.ErrMemoryNotFound
	}
	// As the SQLite store: the same memory already in the project goes.
	m.all[i].Project = project
	text := m.all[i].Text
	m.all = slices.DeleteFunc(m.all, func(mem ports.Memory) bool {
		return mem.ID != id && mem.Project == project && mem.Text == text
	})
	return nil
}

// newMemoryEnv is the env of the files, with the memory as a feed, which
// a scope includes.
func newMemoryEnv(t *testing.T) (*env, *memMemories) {
	t.Helper()
	e, mems := newEnv(t), &memMemories{}
	e.ix = knowledge.New(knowledge.Deps{
		Index: e.index, Protected: []string{e.data}, Batch: 2,
		Embedder: func() (ports.Embedder, error) { return e.embedder, nil },
		Sources:  func() []scope.FileSource { e.mu.Lock(); defer e.mu.Unlock(); return files(e.sources) },
		Scopes:   includes(ports.KnowledgeMemory),
		Content:  []ports.KnowledgeFeed{knowledge.Memory(mems)},
	})
	return e, mems
}

func (m *memIndex) memory(id ports.MemoryID) []ports.KnowledgeChunk {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: string(id)}]
}

func TestMemoriesAreIndexedOneSectionEach(t *testing.T) {
	e, mems := newMemoryEnv(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)
	a, _ := mems.SaveMemory(ctx, ports.Memory{Text: "Claire prefers Monday", CreatedAt: at})
	b, _ := mems.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance", CreatedAt: at})
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	chunks := e.index.memory(a)
	if len(chunks) != 1 || chunks[0].Text != "Claire prefers Monday" || !chunks[0].Meta.Date.Equal(at) {
		t.Fatalf("chunks %+v", chunks)
	}
	sources, _ := e.index.Sources(ctx)
	for _, s := range sources {
		if s.Kind == ports.KnowledgeMemory && s.Ref == string(a) && s.Fingerprint != knowledge.Fingerprint("Claire prefers Monday") {
			t.Errorf("fingerprint %s", s.Fingerprint)
		}
	}
	// Unchanged: nothing embedded again; a memory gone: forgotten.
	before := e.embedder.Embedded()
	_ = mems.DeleteMemory(ctx, b)
	_ = e.ix.Run(ctx)
	if e.embedder.Embedded() != before {
		t.Error("unchanged memories were embedded again")
	}
	if got := e.index.holds(ports.KnowledgeMemory); !slices.Equal(got, []string{string(a)}) {
		t.Fatalf("memories indexed %v", got)
	}
}

func TestAMemoryGoneBeforeItIsReadIsSkipped(t *testing.T) {
	ctx := context.Background()
	mems := &memMemories{}
	kept, _ := mems.SaveMemory(ctx, ports.Memory{Text: "Claire prefers Monday"})
	f := knowledge.Memory(mems)
	if f.Kind() != ports.KnowledgeMemory {
		t.Fatalf("kind %s", f.Kind())
	}
	var read []string
	each := func(ref string, sections []ports.KnowledgeSection) error {
		read = append(read, ref)
		if len(sections) != 1 || sections[0].Text != "Claire prefers Monday" {
			t.Errorf("sections %+v", sections)
		}
		return nil
	}
	if failures, err := f.Read(ctx, []string{"9", string(kept)}, each); err != nil || len(failures) != 0 || !slices.Equal(read, []string{string(kept)}) {
		t.Errorf("read of an unknown memory and a kept one: %v, %v, %v", read, failures, err)
	}
	mems.listErr = errBroken
	read = nil
	if _, err := f.Read(ctx, []string{string(kept)}, each); err != nil || len(read) != 0 {
		t.Errorf("read while the store fails: %v, %v", read, err)
	}
	// A store that cannot be listed holds what is indexed.
	indexed := []ports.KnowledgeSource{{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: string(kept)}}}
	sources := []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeMemory}}
	got, err := f.List(ctx, sources, indexed)
	if err != nil || len(got.Items) != 0 || !slices.Equal(got.Held, []string{string(kept)}) {
		t.Errorf("list: %+v, %v", got, err)
	}
	// A stopped read stops at once.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Read(stopped, []string{string(kept)}, each); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped read: %v", err)
	}
}

func TestTheIndexFollowsTheMemoriesWrittenThroughKleia(t *testing.T) {
	e, mems := newMemoryEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.ix.Start(ctx)
	memories := knowledge.IndexedMemories(mems, e.ix, e.index)
	id, err := memories.SaveMemory(ctx, ports.Memory{Text: "Claire prefers Monday"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(e.index.memory(id)) != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("a saved memory was not indexed: %v", e.index.holds(ports.KnowledgeMemory))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := memories.DeleteMemory(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeMemory); len(got) != 0 {
		t.Fatalf("a deleted memory is still indexed: %v", got)
	}
	// A failed save asks for nothing; a failed delete forgets nothing.
	mems.writeErr = errBroken
	if _, err := memories.SaveMemory(ctx, ports.Memory{Text: "x"}); !errors.Is(err, errBroken) {
		t.Errorf("save: %v", err)
	}
	if err := memories.DeleteMemory(ctx, "gone"); !errors.Is(err, ports.ErrMemoryNotFound) {
		t.Errorf("delete: %v", err)
	}
}

// A memory moved to another project leaves the index at once, and so does
// the same memory already there, which the move deletes (ADR 0082).
func TestAMovedMemoryLeavesTheIndexAtOnce(t *testing.T) {
	e, mems := newMemoryEnv(t)
	ctx := context.Background()
	memories := knowledge.IndexedMemories(mems, e.ix, e.index)
	moved, _ := mems.SaveMemory(ctx, ports.Memory{Text: "The plumber is Marc", Project: "renovation"})
	dup, _ := mems.SaveMemory(ctx, ports.Memory{Text: "The plumber is Marc", Project: "wedding"})
	kept, _ := mems.SaveMemory(ctx, ports.Memory{Text: "The venue is in Lyon", Project: "wedding"})
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := memories.MoveMemory(ctx, moved, "wedding"); err != nil {
		t.Fatal(err)
	}
	if got := e.index.holds(ports.KnowledgeMemory); !slices.Equal(got, []string{string(kept)}) {
		t.Fatalf("indexed after the move %v, want only %s (not %s nor %s)", got, kept, moved, dup)
	}
	if err := e.ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.index.memory(moved); len(c) != 1 || c[0].Meta.Project != "wedding" {
		t.Fatalf("indexed again in its project: %+v", c)
	}
	if err := memories.MoveMemory(ctx, "gone", "wedding"); !errors.Is(err, ports.ErrMemoryNotFound) {
		t.Errorf("unknown: %v", err)
	}
	mems.listErr = errBroken
	if err := memories.MoveMemory(ctx, moved, ""); !errors.Is(err, errBroken) {
		t.Errorf("a store that cannot be listed: %v", err)
	}
}
