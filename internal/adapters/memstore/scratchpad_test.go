package memstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

func TestScratchpadGoesWithItsConversation(t *testing.T) {
	ctx := context.Background()
	when := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	store := memstore.New()
	if _, err := store.SetScratchpad(ctx, "c1", "x", when); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown conversation: %v", err)
	}
	for _, id := range []string{"c1", "c2"} {
		if err := store.Save(ctx, newConversation(id, "t", "hi", when)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.SetScratchpad(ctx, ports.ConversationID(id), "plan "+id, when); err != nil {
			t.Fatal(err)
		}
	}
	// Saving the conversation again keeps it.
	if err := store.Save(ctx, newConversation("c1", "t2", "hi", when)); err != nil {
		t.Fatal(err)
	}
	if scratchpad, _ := store.Scratchpad(ctx, "c1"); scratchpad.Content != "plan c1" {
		t.Fatalf("c1 = %+v", scratchpad)
	}
	store.Forget("c1")
	if _, err := store.Delete(ctx, "c2"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []ports.ConversationID{"c1", "c2"} {
		if scratchpad, _ := store.Scratchpad(ctx, id); scratchpad.Content != "" {
			t.Fatalf("%s kept %q", id, scratchpad.Content)
		}
	}
}
