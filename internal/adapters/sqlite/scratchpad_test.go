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
	s, path := openTest(t)
	c := sample()
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Scratchpad(ctx, c.ID); err != nil || p != (ports.Scratchpad{}) {
		t.Fatalf("before any write: %+v, %v", p, err)
	}
	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	if _, err := s.SetScratchpad(ctx, c.ID, "3/10 zorblax done", at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetScratchpad(ctx, c.ID, "4/10 zorblax done", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// A save of the conversation (after each turn) keeps the scratchpad.
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	p, err := s2.Scratchpad(ctx, c.ID)
	if err != nil || p.Content != "4/10 zorblax done" || !p.UpdatedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("reopened: %+v, %v", p, err)
	}
	// No search reads it.
	hits, err := s2.Search(ctx, "zorblax")
	if err != nil || len(hits) != 0 {
		t.Fatalf("search found the scratchpad: %+v, %v", hits, err)
	}
	// It goes with its conversation.
	if _, err := s2.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scratchpads`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d scratchpads left, %v", n, err)
	}
}

func TestScratchpadUnknownConversation(t *testing.T) {
	s, _ := openTest(t)
	_, err := s.SetScratchpad(context.Background(), "nope", "x", time.Now())
	if !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestScratchpadClosedDatabase(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	_ = s.Close()
	if _, err := s.Scratchpad(ctx, "c1"); err == nil {
		t.Fatal("read on a closed database")
	}
	if _, err := s.SetScratchpad(ctx, "c1", "x", time.Now()); err == nil || errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("write on a closed database: %v", err)
	}
}
