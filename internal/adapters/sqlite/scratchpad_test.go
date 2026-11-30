package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestScratchpadRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, path := openTest(t)
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if scratchpad, err := store.Scratchpad(ctx, conversation.ID); err != nil || scratchpad != (ports.Scratchpad{}) {
		t.Fatalf("before any write: %+v, %v", scratchpad, err)
	}
	when := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	if _, err := store.SetScratchpad(ctx, conversation.ID, "3/10 zorblax done", when); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetScratchpad(ctx, conversation.ID, "4/10 zorblax done", when.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// A save of the conversation (after each turn) keeps the scratchpad.
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	scratchpad, err := reopened.Scratchpad(ctx, conversation.ID)
	if err != nil || scratchpad.Content != "4/10 zorblax done" || !scratchpad.UpdatedAt.Equal(when.Add(time.Minute)) {
		t.Fatalf("reopened: %+v, %v", scratchpad, err)
	}
	// No search reads it.
	hits, err := reopened.Search(ctx, "zorblax")
	if err != nil || len(hits) != 0 {
		t.Fatalf("search found the scratchpad: %+v, %v", hits, err)
	}
	// It goes with its conversation.
	if _, err := reopened.Delete(ctx, conversation.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := reopened.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM scratchpads`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("%d scratchpads left, %v", count, err)
	}
}

func TestScratchpadUnknownConversation(t *testing.T) {
	store, _ := openTest(t)
	_, err := store.SetScratchpad(context.Background(), "nope", "x", time.Now())
	if !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestScratchpadClosedDatabase(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	_ = store.Close()
	if _, err := store.Scratchpad(ctx, "c1"); err == nil {
		t.Fatal("read on a closed database")
	}
	if _, err := store.SetScratchpad(ctx, "c1", "x", time.Now()); err == nil || errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("write on a closed database: %v", err)
	}
}
