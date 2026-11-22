package attachment_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// lockedBlobs is a memBlobs safe for concurrent use, with stored times.
type lockedBlobs struct {
	mu     sync.Mutex
	blobs  map[string][]byte
	stored map[string]time.Time
	at     time.Time
}

func newLockedBlobs(at time.Time) *lockedBlobs {
	return &lockedBlobs{blobs: map[string][]byte{}, stored: map[string]time.Time{}, at: at}
}

func (m *lockedBlobs) Put(_ context.Context, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := string(data)
	m.blobs[id], m.stored[id] = data, m.at
	return id, nil
}

func (m *lockedBlobs) Get(_ context.Context, id string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blobs[id]
	if !ok {
		return nil, ports.ErrAttachmentNotFound
	}
	return b, nil
}

func (m *lockedBlobs) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, id)
	return nil
}

func (m *lockedBlobs) List(context.Context) ([]ports.StoredBlob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ports.StoredBlob
	for id := range m.blobs {
		out = append(out, ports.StoredBlob{ID: id, StoredAt: m.stored[id]})
	}
	return out, nil
}

func (m *lockedBlobs) has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.blobs[id]
	return ok
}

// memConvs is a ConversationStore keeping the attachment ids of each
// conversation, safe for concurrent use.
type memConvs struct {
	ports.ConversationStore
	mu    sync.Mutex
	convs map[ports.ConversationID][]string
	err   error
}

func newMemConvs() *memConvs { return &memConvs{convs: map[ports.ConversationID][]string{}} }

func (m *memConvs) save(id ports.ConversationID, attachments ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.convs[id] = append(m.convs[id], attachments...)
}

func (m *memConvs) Delete(_ context.Context, id ports.ConversationID) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids, ok := m.convs[id]
	if !ok {
		return nil, ports.ErrConversationNotFound
	}
	delete(m.convs, id)
	var orphans []string
	for _, a := range ids {
		if !m.references(a) && !slices.Contains(orphans, a) {
			orphans = append(orphans, a)
		}
	}
	return orphans, nil
}

func (m *memConvs) references(id string) bool {
	for _, ids := range m.convs {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}

func (m *memConvs) AttachmentIDs(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var out []string
	for _, ids := range m.convs {
		out = append(out, ids...)
	}
	return out, nil
}

func text(name, data string) attachment.File { return attachment.File{Name: name, Data: []byte(data)} }

func TestRegisterClaimRelease(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil)
	parts, err := k.Register(ctx, text("a.txt", "a"), text("b.txt", "b"))
	if err != nil || len(parts) != 2 {
		t.Fatalf("register: %v, %v", parts, err)
	}
	got, err := k.Claim([]string{"b", "a"})
	if err != nil || got[0].Name != "b.txt" || got[1].Name != "a.txt" {
		t.Fatalf("claim keeps the order of the ids: %+v, %v", got, err)
	}
	// Refused: the attachments stay registered.
	k.Release([]string{"b", "a"}, false)
	if _, err := k.Claim([]string{"a"}); err != nil {
		t.Fatalf("claim again: %v", err)
	}
	k.Release([]string{"a"}, true)
	if c := code(t, func() error { _, err := k.Claim([]string{"a"}); return err }()); c.Code != errcode.AttachmentNotFound || c.Params["id"] != "a" {
		t.Errorf("a sent attachment is spent: %v", c)
	}
	k.Release([]string{"unknown"}, true) // no effect
}

func TestClaimChecksTheMessage(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), func() ports.AttachmentLimits {
		return ports.AttachmentLimits{MaxCount: 1}
	})
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Register(ctx, text("b.txt", "b")); err != nil {
		t.Fatal(err)
	}
	_, err := k.Claim([]string{"a", "b"})
	if c := code(t, err); c.Code != errcode.AttachmentTooMany {
		t.Errorf("too many: %v", c)
	}
	if _, err := k.Register(ctx, text("x.bin", "\x00")); err == nil {
		t.Error("an unsupported file registered")
	}
}

// The same bytes registered twice are held until both are sent.
func TestRegisteredTwiceIsHeldTwice(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(convs, blobs, nil)
	for range 2 {
		if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := k.Claim([]string{"a"}); err != nil {
		t.Fatal(err)
	}
	convs.save("one", "a")
	k.Release([]string{"a"}, true)
	if err := k.DeleteConversation(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if !blobs.has("a") {
		t.Error("a blob still registered was deleted with a conversation")
	}
}

// The window between Put and Save: a conversation deleted while the same
// bytes are registered for, then saved in, another one never removes them.
// Run with -race.
func TestDeleteNeverRemovesAHeldBlob(t *testing.T) {
	ctx := context.Background()
	for i := range 50 {
		convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
		k := attachment.NewKeeper(convs, blobs, nil)
		if _, err := k.Register(ctx, text("shared.txt", "shared")); err != nil {
			t.Fatal(err)
		}
		k.Release([]string{"shared"}, true)
		convs.save("A", "shared")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := k.DeleteConversation(ctx, "A"); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := k.Register(ctx, text("copy.txt", "shared")); err != nil {
				t.Error(err)
				return
			}
			if _, err := k.Claim([]string{"shared"}); err != nil {
				t.Error(err)
				return
			}
			convs.save("B", "shared")
			k.Release([]string{"shared"}, true)
		}()
		wg.Wait()
		if !blobs.has("shared") {
			t.Fatalf("run %d: the blob of a saved message was deleted", i)
		}
	}
}

func TestDiscardDeletesTheUnsent(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(convs, blobs, nil)
	for _, f := range []attachment.File{text("unsent.txt", "unsent"), text("sending.txt", "sending"), text("saved.txt", "saved"), text("elsewhere.txt", "elsewhere")} {
		if _, err := k.Register(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	// Registered and also referenced by a saved message: kept.
	convs.save("A", "elsewhere")
	if _, err := k.Claim([]string{"sending"}); err != nil {
		t.Fatal(err)
	}
	if err := k.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"unsent": false, "sending": true, "saved": false, "elsewhere": true} {
		if blobs.has(id) != want {
			t.Errorf("%s kept: %v", id, !want)
		}
	}
	convs.err = errors.New("closed")
	if err := k.Discard(ctx); !errors.Is(err, convs.err) {
		t.Errorf("store failure: %v", err)
	}
}

func TestSweep(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	convs, blobs := newMemConvs(), newLockedBlobs(now.Add(-2*time.Hour))
	k := attachment.NewKeeper(convs, blobs, nil)
	for _, id := range []string{"referenced", "orphan"} {
		_, _ = blobs.Put(ctx, []byte(id))
	}
	convs.save("A", "referenced")
	blobs.at = now.Add(-time.Minute)
	_, _ = blobs.Put(ctx, []byte("recent"))
	blobs.at = now.Add(-3 * time.Hour)
	if _, err := k.Register(ctx, text("held.txt", "held")); err != nil {
		t.Fatal(err)
	}
	if err := k.Sweep(ctx, now, attachment.SweepGrace); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"referenced": true, "orphan": false, "recent": true, "held": true} {
		if blobs.has(id) != want {
			t.Errorf("%s kept: %v", id, !want)
		}
	}
	convs.err = errors.New("closed")
	if err := k.Sweep(ctx, now, attachment.SweepGrace); !errors.Is(err, convs.err) {
		t.Errorf("store failure: %v", err)
	}
}
