package history_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// padStore is a scratchpad store that accepts any conversation.
type padStore map[ports.ConversationID]ports.Scratchpad

func (s padStore) Scratchpad(_ context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	return s[id], nil
}

func (s padStore) SetScratchpad(_ context.Context, id ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	s[id] = ports.Scratchpad{Content: content, UpdatedAt: at}
	return s[id], nil
}

func TestScratchpadsFollowTheConversation(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	disk, mem := padStore{}, padStore{}
	pads := w.h.Scratchpads(disk, mem)
	normal, _ := w.h.Open(ctx)
	if _, err := pads.SetScratchpad(ctx, normal, "saved", time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = w.h.Activate(ctx)
	secret := w.h.Current()
	if _, err := pads.SetScratchpad(ctx, secret, "secret", time.Now()); err != nil {
		t.Fatal(err)
	}
	if disk[normal].Content != "saved" || mem[secret].Content != "secret" || disk[secret].Content != "" {
		t.Fatalf("disk %v, memory %v", disk, mem)
	}
	if p, _ := pads.Scratchpad(ctx, secret); p.Content != "secret" {
		t.Fatalf("read = %+v", p)
	}
	// Incognito off: the incognito conversation is discarded, and so is its
	// scratchpad.
	_ = w.h.Deactivate(ctx)
	if p, err := pads.Scratchpad(ctx, secret); err != nil || p.Content != "" {
		t.Fatalf("discarded read = %+v, %v", p, err)
	}
	if _, err := pads.SetScratchpad(ctx, secret, "again", time.Now()); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("discarded write: %v", err)
	}
}
