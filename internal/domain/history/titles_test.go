package history_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// The titles go to the store that holds the conversation; a discarded
// incognito conversation is not found (F15-5).
func TestTitlesRouteByOwner(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	normal, _ := w.h.Open(ctx)
	_ = w.h.Save(ctx, ports.Conversation{ID: normal, Title: "Derived"})
	_ = w.h.Activate(ctx)
	inMemory := w.h.Current()
	_ = w.h.Save(ctx, ports.Conversation{ID: inMemory, Title: "Secret"})
	if replaced, err := w.h.ReplaceTitle(ctx, normal, "Derived", "Generated"); err != nil || !replaced {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
	if err := w.h.SetTitle(ctx, inMemory, "Mine"); err != nil {
		t.Fatal(err)
	}
	if saved, _ := w.disk.Load(ctx, normal); saved.Title != "Generated" {
		t.Fatalf("normal %q", saved.Title)
	}
	if saved, _ := w.mem.Load(ctx, inMemory); saved.Title != "Mine" || !saved.TitleByUser {
		t.Fatalf("incognito %+v", saved)
	}
	_ = w.h.Deactivate(ctx)
	if err := w.h.SetTitle(ctx, inMemory, "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("SetTitle: %v", err)
	}
	if _, err := w.h.ReplaceTitle(ctx, inMemory, "Mine", "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("ReplaceTitle: %v", err)
	}
}
