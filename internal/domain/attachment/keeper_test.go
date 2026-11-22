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

func (m *lockedBlobs) Has(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.blobs[id]
	return ok, nil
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
	// summaries are the summaries saved messages sent, by attachment.
	summaries map[string]ports.AttachmentDerived
	// transcripts are the transcripts saved messages keep, by attachment.
	transcripts map[string]ports.AttachmentTranscript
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

func (m *memConvs) SavedSummary(_ context.Context, id string) (*ports.AttachmentDerived, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.summaries[id]; ok {
		return &d, nil
	}
	return nil, nil
}

func (m *memConvs) SavedTranscript(_ context.Context, id string) (*ports.AttachmentTranscript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if t, ok := m.transcripts[id]; ok {
		return &t, nil
	}
	return nil, nil
}

func text(name, data string) attachment.File { return attachment.File{Name: name, Data: []byte(data)} }

// refs names the attachments registered as text(id+".txt", id).
func refs(ids ...string) []ports.AttachmentRef {
	out := make([]ports.AttachmentRef, len(ids))
	for i, id := range ids {
		out[i] = ports.AttachmentRef{ID: id, Name: id + ".txt"}
	}
	return out
}

func TestRegisterClaimRelease(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil)
	parts, err := k.Register(ctx, text("a.txt", "a"), text("b.txt", "b"))
	if err != nil || len(parts) != 2 {
		t.Fatalf("register: %v, %v", parts, err)
	}
	got, err := k.Claim(refs("b", "a"))
	if err != nil || got[0].Name != "b.txt" || got[1].Name != "a.txt" {
		t.Fatalf("claim keeps the order of the ids: %+v, %v", got, err)
	}
	// Refused: the attachments stay registered.
	k.Release(ctx, refs("b", "a"), false)
	if _, err := k.Claim(refs("a")); err != nil {
		t.Fatalf("claim again: %v", err)
	}
	k.Release(ctx, refs("a"), true)
	if c := code(t, func() error { _, err := k.Claim(refs("a")); return err }()); c.Code != errcode.AttachmentNotFound || c.Params["id"] != "a" {
		t.Errorf("a sent attachment is spent: %v", c)
	}
	k.Release(ctx, refs("unknown"), true) // no effect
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
	_, err := k.Claim(refs("a", "b"))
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
	if _, err := k.Claim(refs("a")); err != nil {
		t.Fatal(err)
	}
	convs.save("one", "a")
	k.Release(ctx, refs("a"), true)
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
		if _, err := k.Claim(refs("shared")); err != nil {
			t.Fatal(err)
		}
		k.Release(ctx, refs("shared"), true)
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
			copyRef := []ports.AttachmentRef{{ID: "shared", Name: "copy.txt"}}
			if _, err := k.Claim(copyRef); err != nil {
				t.Error(err)
				return
			}
			convs.save("B", "shared")
			k.Release(ctx, copyRef, true)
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
	if _, err := k.Claim(refs("sending")); err != nil {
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

func TestHeld(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil)
	if _, err := k.Register(ctx, text("a.txt", "a"), text("b.txt", "b")); err != nil {
		t.Fatal(err)
	}
	got := k.Held([]string{"b", "unknown", "a"})
	if len(got) != 2 || got[0].Name != "b.txt" || got[1].Name != "a.txt" {
		t.Errorf("held: %+v", got)
	}
}

// Removing an attachment before sending frees its registration and deletes
// its blob once nothing holds or references it.
func TestUnregister(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(convs, blobs, nil)
	for _, f := range []attachment.File{text("twice.txt", "twice"), text("twice.txt", "twice"), text("saved.txt", "saved"), text("sending.txt", "sending"), text("alone.txt", "alone")} {
		if _, err := k.Register(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	convs.save("A", "saved")
	if _, err := k.Claim(refs("sending")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alone", "twice", "saved", "sending", "unknown"} {
		if err := k.Unregister(ctx, id, id+".txt"); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	for id, want := range map[string]bool{"alone": false, "twice": true, "saved": true, "sending": true} {
		if blobs.has(id) != want {
			t.Errorf("%s kept: %v", id, !want)
		}
	}
	// The other registration of the same bytes still holds them.
	if _, err := k.Claim(refs("twice")); err != nil {
		t.Errorf("the other registration: %v", err)
	}
	if _, err := k.Claim(refs("alone")); err == nil {
		t.Error("an unregistered attachment can still be claimed")
	}
	k.Release(ctx, refs("twice"), false)
	if err := k.Unregister(ctx, "twice", "twice.txt"); err != nil || blobs.has("twice") {
		t.Errorf("last registration: %v, kept %v", err, blobs.has("twice"))
	}
	if _, err := k.Register(ctx, text("fail.txt", "fail")); err != nil {
		t.Fatal(err)
	}
	convs.err = errors.New("closed")
	if err := k.Unregister(ctx, "fail", "fail.txt"); !errors.Is(err, convs.err) {
		t.Errorf("store failure: %v", err)
	}
}

// A chip removed while its message was being sent, then refused: the blob
// is deleted once released, unless a saved message references it.
func TestUnregisterWhileClaimed(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(convs, blobs, nil)
	if _, err := k.Register(ctx, text("a.txt", "a"), text("saved.txt", "saved")); err != nil {
		t.Fatal(err)
	}
	convs.save("A", "saved")
	if _, err := k.Claim(refs("a", "saved")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "saved"} {
		if err := k.Unregister(ctx, id, id+".txt"); err != nil {
			t.Fatal(err)
		}
	}
	if !blobs.has("a") {
		t.Fatal("a claimed blob was deleted")
	}
	k.Release(ctx, refs("a", "saved"), false)
	if blobs.has("a") || !blobs.has("saved") {
		t.Errorf("a kept: %v, saved kept: %v", blobs.has("a"), blobs.has("saved"))
	}
	if _, err := k.Claim(refs("a")); err == nil {
		t.Error("a released and removed attachment can still be claimed")
	}
	// A store failure leaves the blob to the sweep.
	if _, err := k.Register(ctx, text("b.txt", "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Claim(refs("b")); err != nil {
		t.Fatal(err)
	}
	if err := k.Unregister(ctx, "b", "b.txt"); err != nil {
		t.Fatal(err)
	}
	convs.err = errors.New("closed")
	k.Release(ctx, refs("b"), false)
	if !blobs.has("b") {
		t.Error("deleted without knowing the references")
	}
}

// Each blob the Keeper deletes is told, whichever path deletes it: the
// removal of a chip, a deleted conversation, the startup sweep.
func TestOnDelete(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Now().Add(-2*time.Hour))
	var deleted []string
	k := attachment.NewKeeper(convs, blobs, nil, attachment.WithOnDelete(func(id string) { deleted = append(deleted, id) }))
	for _, f := range []attachment.File{text("chip.txt", "chip"), text("conv.txt", "conv")} {
		if _, err := k.Register(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.Unregister(ctx, "chip", "chip.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Claim(refs("conv")); err != nil {
		t.Fatal(err)
	}
	convs.save("A", "conv")
	k.Release(ctx, refs("conv"), true)
	if err := k.DeleteConversation(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	_, _ = blobs.Put(ctx, []byte("stray"))
	if err := k.Sweep(ctx, time.Now(), attachment.SweepGrace); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(deleted, []string{"chip", "conv", "stray"}) {
		t.Errorf("deleted %v", deleted)
	}
}

// Removing the first of two files with the same bytes keeps the second,
// under its own name: the interface names the file it removes.
func TestRemoveTheFirstOfTwoFilesWithTheSameBytes(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	if _, err := k.Register(ctx, text("photo.txt", "same"), text("copy.txt", "same")); err != nil {
		t.Fatal(err)
	}
	if err := k.Unregister(ctx, "same", "photo.txt"); err != nil {
		t.Fatal(err)
	}
	if !blobs.has("same") {
		t.Fatal("the bytes of the other file were deleted")
	}
	if held := k.Held([]string{"same"}); len(held) != 1 || held[0].Name != "copy.txt" {
		t.Errorf("held %+v", held)
	}
	photo := []ports.AttachmentRef{{ID: "same", Name: "photo.txt"}}
	if c := code(t, func() error { _, err := k.Claim(photo); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("the removed file was claimed: %v", c)
	}
	got, err := k.Claim([]ports.AttachmentRef{{ID: "same", Name: "copy.txt"}})
	if err != nil || got[0].Name != "copy.txt" {
		t.Fatalf("claim %+v, %v", got, err)
	}
	// A name never registered for the id, and an unknown id: no-ops.
	if err := k.Unregister(ctx, "same", "other.txt"); err != nil || !blobs.has("same") {
		t.Errorf("unknown name: %v", err)
	}
}

// Two messages sent at once with the same bytes under two names each claim
// their own file; a third claim of the bytes finds none left.
func TestConcurrentSendsOfTheSameBytes(t *testing.T) {
	ctx := context.Background()
	convs, blobs := newMemConvs(), newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(convs, blobs, nil)
	if _, err := k.Register(ctx, text("photo.txt", "same"), text("copy.txt", "same")); err != nil {
		t.Fatal(err)
	}
	names := []string{"photo.txt", "copy.txt"}
	var wg sync.WaitGroup
	got := make([]string, 2)
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ref := []ports.AttachmentRef{{ID: "same", Name: name}}
			parts, err := k.Claim(ref)
			if err != nil {
				t.Error(err)
				return
			}
			got[i] = parts[0].Name
			convs.save(ports.ConversationID(name), "same")
			k.Release(ctx, ref, true)
		}()
	}
	wg.Wait()
	if got[0] != "photo.txt" || got[1] != "copy.txt" {
		t.Errorf("sent under %q", got)
	}
	if held := k.Held([]string{"same"}); len(held) != 0 {
		t.Errorf("still held %+v", held)
	}
	if _, err := k.Claim([]ports.AttachmentRef{{ID: "same", Name: "photo.txt"}}); err == nil {
		t.Error("a spent file was claimed again")
	}
	if !blobs.has("same") {
		t.Error("the bytes of saved messages were deleted")
	}
}

// A claim refused by the limits claims nothing.
func TestRefusedClaimClaimsNothing(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), func() ports.AttachmentLimits {
		return ports.AttachmentLimits{MaxCount: 1}
	})
	for _, f := range []attachment.File{text("a.txt", "a"), text("b.txt", "b")} {
		if _, err := k.Register(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := k.Claim(refs("a", "b")); err == nil {
		t.Fatal("over the count")
	}
	if _, err := k.Claim(refs("a")); err != nil {
		t.Errorf("a stays claimable: %v", err)
	}
	if _, err := k.Claim(refs("b", "zzz")); err == nil {
		t.Fatal("unknown id")
	}
	if _, err := k.Claim(refs("b")); err != nil {
		t.Errorf("b stays claimable: %v", err)
	}
}
