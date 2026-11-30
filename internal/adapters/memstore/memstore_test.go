package memstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

func newConversation(id, title, text string, when time.Time) ports.Conversation {
	return ports.Conversation{
		ID: ports.ConversationID(id), Title: title, UpdatedAt: when,
		Messages: []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: text}}}},
	}
}

func TestSaveLoadDelete(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	if _, err := store.Load(ctx, "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	conversation := newConversation("a", "T", "hello", time.Now())
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Messages[0].Role = ports.RoleAssistant // the store keeps its own copy
	got, err := store.Load(ctx, "a")
	if err != nil || got.Messages[0].Role != ports.RoleUser {
		t.Fatalf("load %+v (err %v)", got, err)
	}
	store.Forget("a")
	store.Forget("a")
	if _, err := store.Load(ctx, "a"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestListSearchPin(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	now := time.Now()
	_ = store.Save(ctx, newConversation("old", "Old", "Lisbon trip", now.Add(-time.Hour)))
	_ = store.Save(ctx, newConversation("new", "New", "report", now))
	list, _ := store.List(ctx)
	if len(list) != 2 || list[0].ID != "new" {
		t.Fatalf("list %+v", list)
	}
	if err := store.SetPinned(ctx, "old", true); err != nil {
		t.Fatal(err)
	}
	if list, _ = store.List(ctx); list[0].ID != "old" || !list[0].Pinned {
		t.Fatalf("pinned first: %+v", list)
	}
	if found, _ := store.Search(ctx, "lisbon"); len(found) != 1 || found[0].ID != "old" {
		t.Fatalf("search %+v", found)
	}
	if found, _ := store.Search(ctx, "NEW"); len(found) != 1 || found[0].ID != "new" {
		t.Fatalf("title search %+v", found)
	}
	if err := store.SetPinned(ctx, "nope", true); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("pin unknown: %v", err)
	}
}
