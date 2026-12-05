package history_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

type world struct {
	h        *history.History
	disk     *fakeStore // stands for SQLite
	mem      *fakeStore
	settings ports.Settings
	told     []ports.ConversationID
	canceled []ports.ConversationID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{disk: newFake(), mem: newFake()}
	w.settings.Incognito = ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	n := 0
	h, err := history.New(history.Deps{
		Persisted: w.disk, Memory: w.mem,
		Mode:      incognito.New(func() ports.Settings { return w.settings }),
		NewID:     func() ports.ConversationID { n++; return ports.ConversationID(fmt.Sprintf("c%d", n)) },
		OnCurrent: func(id ports.ConversationID) { w.told = append(w.told, id) },
	})
	if err != nil {
		t.Fatal(err)
	}
	h.SetCanceller(func(id ports.ConversationID) bool { w.canceled = append(w.canceled, id); return true })
	w.h = h
	return w
}

func has(s *fakeStore, id ports.ConversationID) bool {
	_, err := s.Load(context.Background(), id)
	return err == nil
}

func TestNewRequiresStoresAndMode(t *testing.T) {
	if _, err := history.New(history.Deps{}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestOpenRoutesByMode(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	normal, _ := w.h.Open(ctx)
	if !has(w.disk, normal) || has(w.mem, normal) || w.h.Current() != normal {
		t.Fatal("a normal conversation belongs to the database")
	}
	_ = w.h.Activate(ctx)
	inc := w.h.Current()
	if !has(w.mem, inc) || has(w.disk, inc) {
		t.Fatal("an incognito conversation belongs to memory")
	}
	if !w.h.State().Active {
		t.Fatal("state delegates to the mode")
	}
}

func TestOpenWithHistorySwitchNotInEffect(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.settings.Incognito.History = false
	_ = w.h.Activate(ctx)
	if !has(w.disk, w.h.Current()) {
		t.Fatal("the conversation must be persisted")
	}
	// Persisted, it is still incognito: it is never indexed (ADR 0066).
	if c, _ := w.disk.Load(ctx, w.h.Current()); !c.Incognito {
		t.Fatal("the persisted conversation forgot it is incognito")
	}
	_ = w.h.Deactivate(ctx)
	if c, _ := w.disk.Load(ctx, w.h.Current()); c.Incognito {
		t.Fatal("a normal conversation is not incognito")
	}
}

func TestStatusIsFrozenAndSaveFollowsOwner(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	_ = w.h.Activate(ctx)
	id := w.h.Current()
	w.settings.Incognito.History = false
	if err := w.h.Save(ctx, ports.Conversation{ID: id, Title: "secret"}); err != nil {
		t.Fatal(err)
	}
	if has(w.disk, id) {
		t.Fatal("saved to the database")
	}
	if c, _ := w.mem.Load(ctx, id); c.Title != "secret" {
		t.Fatal("not saved in memory")
	}
	// A normal conversation keeps being persisted while incognito is on.
	_ = w.h.Deactivate(ctx)
	normal := w.h.Current()
	_ = w.h.Activate(ctx)
	_ = w.h.Save(ctx, ports.Conversation{ID: normal, Title: "kept"})
	if c, _ := w.disk.Load(ctx, normal); c.Title != "kept" {
		t.Fatal("a normal conversation stays persisted")
	}
}

func TestToggleRotatesBothWays(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	first, _ := w.h.Open(ctx)
	_ = w.h.Activate(ctx)
	inc := w.h.Current()
	if inc == first || w.told[len(w.told)-1] != inc || !has(w.disk, first) {
		t.Fatalf("activate: current %q, told %v", inc, w.told)
	}
	_ = w.h.Deactivate(ctx)
	last := w.h.Current()
	if last == inc || w.told[len(w.told)-1] != last || !has(w.disk, last) {
		t.Fatalf("deactivate: current %q, told %v", last, w.told)
	}
	if has(w.mem, inc) {
		t.Fatal("the incognito conversation must be discarded")
	}
	if _, err := w.h.Load(ctx, inc); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("load of a discarded conversation: %v", err)
	}
	if len(w.canceled) != 1 || w.canceled[0] != inc {
		t.Fatalf("running requests canceled: %v", w.canceled)
	}
	before := len(w.told)
	_ = w.h.Deactivate(ctx) // already off: nothing changes
	if len(w.told) != before || w.h.Current() != last {
		t.Fatal("a toggle that changes nothing must not rotate")
	}
}

func TestLateSaveDoesNotResurrect(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	_ = w.h.Activate(ctx)
	inc := w.h.Current()
	_ = w.h.Deactivate(ctx)
	err := w.h.Save(ctx, ports.Conversation{ID: inc, Title: "late"})
	if !errors.Is(err, ports.ErrConversationNotFound) || has(w.mem, inc) || has(w.disk, inc) {
		t.Fatalf("late save: %v", err)
	}
}

func TestListSearchPinActOnPersistedOnly(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	normal, _ := w.h.Open(ctx)
	_ = w.h.Save(ctx, ports.Conversation{ID: normal, Title: "Lisbon"})
	_ = w.h.Activate(ctx)
	_ = w.h.Save(ctx, ports.Conversation{ID: w.h.Current(), Title: "Lisbon secret"})
	list, _ := w.h.List(ctx)
	found, _ := w.h.Search(ctx, "Lisbon")
	if len(list) != 1 || len(found) != 1 || found[0].ID != normal {
		t.Fatalf("list %+v search %+v", list, found)
	}
	if err := w.h.SetPinned(ctx, normal, true); err != nil {
		t.Fatal(err)
	}
	if err := w.h.SetPinned(ctx, w.h.Current(), true); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("pinning an incognito conversation: %v", err)
	}
}

// fakeStore is a minimal in-memory store; the domain tests do not import
// adapters.
type fakeStore struct {
	convs map[ports.ConversationID]ports.Conversation
}

func newFake() *fakeStore { return &fakeStore{convs: map[ports.ConversationID]ports.Conversation{}} }

func (s *fakeStore) Save(_ context.Context, c ports.Conversation) error {
	s.convs[c.ID] = c
	return nil
}

func (s *fakeStore) Load(_ context.Context, id ports.ConversationID) (ports.Conversation, error) {
	c, ok := s.convs[id]
	if !ok {
		return c, ports.ErrConversationNotFound
	}
	return c, nil
}

func (s *fakeStore) Forget(id ports.ConversationID) { delete(s.convs, id) }

func (s *fakeStore) Delete(_ context.Context, id ports.ConversationID) ([]string, error) {
	if _, ok := s.convs[id]; !ok {
		return nil, ports.ErrConversationNotFound
	}
	delete(s.convs, id)
	return nil, nil
}

func (s *fakeStore) AttachmentIDs(context.Context) ([]string, error) { return nil, nil }

func (s *fakeStore) SavedSummary(context.Context, string) (*ports.AttachmentDerived, error) {
	return nil, nil
}

func (s *fakeStore) SavedTranscript(context.Context, string) (*ports.AttachmentTranscript, error) {
	return nil, nil
}

func (s *fakeStore) List(context.Context) ([]ports.ConversationSummary, error) {
	var out []ports.ConversationSummary
	for _, c := range s.convs {
		out = append(out, ports.ConversationSummary{ID: c.ID, Title: c.Title})
	}
	return out, nil
}

func (s *fakeStore) Search(ctx context.Context, _ string) ([]ports.ConversationSummary, error) {
	return s.List(ctx)
}

func (s *fakeStore) SetPinned(_ context.Context, id ports.ConversationID, _ bool) error {
	_, err := s.Load(context.Background(), id)
	return err
}

func (s *fakeStore) SetTitle(_ context.Context, id ports.ConversationID, title string) error {
	conversation, err := s.Load(context.Background(), id)
	if err != nil {
		return err
	}
	conversation.Title, conversation.TitleByUser = title, true
	s.convs[id] = conversation
	return nil
}

func (s *fakeStore) ReplaceTitle(_ context.Context, id ports.ConversationID, from, title string) (bool, error) {
	conversation, err := s.Load(context.Background(), id)
	if err != nil || conversation.TitleByUser || conversation.Title != from {
		return false, err
	}
	conversation.Title = title
	s.convs[id] = conversation
	return true, nil
}

func TestIsIncognito(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	normal, _ := w.h.Open(ctx)
	_ = w.h.Activate(ctx)
	inc := w.h.Current()
	if w.h.IsIncognito(normal) || !w.h.IsIncognito(inc) {
		t.Fatal("normal and incognito conversations are mixed up")
	}
	_ = w.h.Deactivate(ctx)
	if !w.h.IsIncognito(inc) || w.h.IsIncognito(normal) {
		t.Fatal("a discarded incognito conversation must stay known")
	}
}

func TestOpenReusesAnEmptyCurrentConversation(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	a, _ := w.h.Open(ctx)
	if b, _ := w.h.Open(ctx); b != a {
		t.Fatalf("empty current: %s, want %s", b, a)
	}
	c, _ := w.disk.Load(ctx, a)
	c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser})
	if err := w.h.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if b, _ := w.h.Open(ctx); b == a {
		t.Fatal("a conversation with a message must not be reused")
	}
}

func TestOpenReusesWithinItsMode(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	normal, _ := w.h.Open(ctx)
	_ = w.h.Activate(ctx)
	inc := w.h.Current()
	if inc == normal {
		t.Fatal("turning incognito on opens an incognito conversation")
	}
	if id, _ := w.h.Open(ctx); id != inc || !has(w.mem, id) || has(w.disk, id) {
		t.Fatalf("open %s: the empty incognito conversation is reused, in memory", id)
	}
}

func TestDeleteForgetsTheCurrentConversation(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	a, _ := w.h.Open(ctx)
	if _, err := w.h.Delete(ctx, a); err != nil {
		t.Fatal(err)
	}
	if w.h.Current() != "" || has(w.disk, a) {
		t.Fatal("the deleted conversation must be gone and no longer current")
	}
	if b, _ := w.h.Open(ctx); b == a || b == "" {
		t.Fatalf("open after delete: %s", b)
	}
	if _, err := w.h.Delete(ctx, "nope"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}
