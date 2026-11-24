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
	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	s := memstore.New()
	if _, err := s.SetScratchpad(ctx, "c1", "x", at); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown conversation: %v", err)
	}
	for _, id := range []string{"c1", "c2"} {
		if err := s.Save(ctx, conv(id, "t", "hi", at)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetScratchpad(ctx, ports.ConversationID(id), "plan "+id, at); err != nil {
			t.Fatal(err)
		}
	}
	// Saving the conversation again keeps it.
	if err := s.Save(ctx, conv("c1", "t2", "hi", at)); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Scratchpad(ctx, "c1"); p.Content != "plan c1" {
		t.Fatalf("c1 = %+v", p)
	}
	s.Forget("c1")
	if _, err := s.Delete(ctx, "c2"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []ports.ConversationID{"c1", "c2"} {
		if p, _ := s.Scratchpad(ctx, id); p.Content != "" {
			t.Fatalf("%s kept %q", id, p.Content)
		}
	}
}
