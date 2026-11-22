package memstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

func conv(id, title, text string, at time.Time) ports.Conversation {
	return ports.Conversation{
		ID: ports.ConversationID(id), Title: title, UpdatedAt: at,
		Messages: []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: text}}}},
	}
}

func TestSaveLoadDelete(t *testing.T) {
	ctx := context.Background()
	s := memstore.New()
	if _, err := s.Load(ctx, "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	c := conv("a", "T", "hello", time.Now())
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Messages[0].Role = ports.RoleAssistant // the store keeps its own copy
	got, err := s.Load(ctx, "a")
	if err != nil || got.Messages[0].Role != ports.RoleUser {
		t.Fatalf("load %+v (err %v)", got, err)
	}
	s.Forget("a")
	s.Forget("a")
	if _, err := s.Load(ctx, "a"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestListSearchPin(t *testing.T) {
	ctx := context.Background()
	s := memstore.New()
	now := time.Now()
	_ = s.Save(ctx, conv("old", "Old", "Lisbon trip", now.Add(-time.Hour)))
	_ = s.Save(ctx, conv("new", "New", "report", now))
	list, _ := s.List(ctx)
	if len(list) != 2 || list[0].ID != "new" {
		t.Fatalf("list %+v", list)
	}
	if err := s.SetPinned(ctx, "old", true); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.List(ctx); list[0].ID != "old" || !list[0].Pinned {
		t.Fatalf("pinned first: %+v", list)
	}
	if found, _ := s.Search(ctx, "lisbon"); len(found) != 1 || found[0].ID != "old" {
		t.Fatalf("search %+v", found)
	}
	if found, _ := s.Search(ctx, "NEW"); len(found) != 1 || found[0].ID != "new" {
		t.Fatalf("title search %+v", found)
	}
	if err := s.SetPinned(ctx, "nope", true); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("pin unknown: %v", err)
	}
}
