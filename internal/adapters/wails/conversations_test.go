package wails_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func newConversations(t *testing.T) (*wails.ConversationService, *[]string) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var events []string
	return wails.NewConversationService(store, func(e string) { events = append(events, e) }), &events
}

func TestConversationLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, events := newConversations(t)
	a, err := svc.Create(ctx)
	if err != nil || a.ID == "" {
		t.Fatalf("create: %+v, %v", a, err)
	}
	b, _ := svc.Create(ctx)
	if err := svc.Rename(ctx, b.ID, "  Budget Q1 "); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPinned(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != a.ID || !list[0].Pinned || list[1].Title != "Budget Q1" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	found, err := svc.Search(ctx, "budget")
	if err != nil || len(found) != 1 || found[0].ID != b.ID {
		t.Fatalf("search: %+v, %v", found, err)
	}
	if len(*events) != 4 {
		t.Errorf("events %v", *events)
	}
}

func TestUnknownConversationIsACode(t *testing.T) {
	svc, _ := newConversations(t)
	err := svc.SetPinned(context.Background(), "nope", true)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
		t.Fatalf("%v", err)
	}
	err = svc.Rename(context.Background(), "nope", "x")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound {
		t.Fatalf("%v", err)
	}
	err = svc.Delete(context.Background(), "nope")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
		t.Fatalf("%v", err)
	}
}

func TestDeleteConversation(t *testing.T) {
	ctx := context.Background()
	svc, events := newConversations(t)
	a, _ := svc.Create(ctx)
	b, _ := svc.Create(ctx)
	if err := svc.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if len(*events) != 3 {
		t.Errorf("events %v", *events)
	}
}

func TestDeleteGoesThroughTheRemover(t *testing.T) {
	ctx := context.Background()
	svc, _ := newConversations(t)
	var removed []ports.ConversationID
	wails.WithRemover(svc, func(_ context.Context, id ports.ConversationID) error {
		removed = append(removed, id)
		return nil
	})
	if err := svc.Delete(ctx, "c1"); err != nil || len(removed) != 1 || removed[0] != "c1" {
		t.Fatalf("delete: %v, %v", removed, err)
	}
}
