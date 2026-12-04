package wails_test

import (
	"context"
	"fmt"
	"testing"
	"time"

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
	return wails.NewConversationService(store, func(event string) { events = append(events, event) }), &events
}

func TestConversationLifecycle(t *testing.T) {
	ctx := context.Background()
	service, events := newConversations(t)
	first, err := service.Create(ctx)
	if err != nil || first.ID == "" {
		t.Fatalf("create: %+v, %v", first, err)
	}
	second, _ := service.Create(ctx)
	if err := service.Rename(ctx, second.ID, "  Budget Q1 "); err != nil {
		t.Fatal(err)
	}
	if err := service.SetPinned(ctx, first.ID, true); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != first.ID || !list[0].Pinned || list[1].Title != "Budget Q1" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	found, err := service.Search(ctx, "budget")
	if err != nil || len(found) != 1 || found[0].ID != second.ID {
		t.Fatalf("search: %+v, %v", found, err)
	}
	if len(*events) != 4 {
		t.Errorf("events %v", *events)
	}
}

func TestUnknownConversationIsACode(t *testing.T) {
	service, _ := newConversations(t)
	err := service.SetPinned(context.Background(), "nope", true)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
		t.Fatalf("%v", err)
	}
	err = service.Rename(context.Background(), "nope", "x")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound {
		t.Fatalf("%v", err)
	}
	err = service.Delete(context.Background(), "nope")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
		t.Fatalf("%v", err)
	}
}

func TestDeleteConversation(t *testing.T) {
	ctx := context.Background()
	service, events := newConversations(t)
	first, _ := service.Create(ctx)
	second, _ := service.Create(ctx)
	if err := service.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if len(*events) != 3 {
		t.Errorf("events %v", *events)
	}
}

func TestDeleteGoesThroughTheRemover(t *testing.T) {
	ctx := context.Background()
	service, _ := newConversations(t)
	var removed []ports.ConversationID
	wails.WithRemover(service, func(_ context.Context, id ports.ConversationID) error {
		removed = append(removed, id)
		return nil
	})
	if err := service.Delete(ctx, "c1"); err != nil || len(removed) != 1 || removed[0] != "c1" {
		t.Fatalf("delete: %v, %v", removed, err)
	}
}

// Fork goes through the forker with the trimmed title, tells the interface
// the list changed and returns the copy.
func TestForkGoesThroughTheForker(t *testing.T) {
	ctx := context.Background()
	service, events := newConversations(t)
	type request struct {
		source ports.ConversationID
		index  int
		title  string
	}
	var asked []request
	wails.WithForker(service, func(_ context.Context, source ports.ConversationID, index int, title string) (ports.ConversationSummary, error) {
		asked = append(asked, request{source, index, title})
		return ports.ConversationSummary{ID: "c2", Title: title, Contaminated: true, UpdatedAt: time.Now()}, nil
	})
	copied, err := service.Fork(ctx, "c1", 3, "  Trip (fork) ")
	if err != nil || copied.ID != "c2" || copied.Title != "Trip (fork)" || !copied.Tainted || copied.UpdatedAt == "" {
		t.Fatalf("fork: %+v, %v", copied, err)
	}
	if len(asked) != 1 || asked[0] != (request{"c1", 3, "Trip (fork)"}) {
		t.Fatalf("asked %+v", asked)
	}
	if len(*events) != 1 || (*events)[0] != wails.ConversationsChangedEvent {
		t.Errorf("events %v", *events)
	}
}

// A refused fork returns its code, with the id of an unknown conversation,
// and tells the interface nothing; without a forker, it is internal.
func TestForkRefusals(t *testing.T) {
	ctx := context.Background()
	service, events := newConversations(t)
	if _, err := service.Fork(ctx, "c1", 1, "x"); !hasCode(err, errcode.Internal) {
		t.Fatalf("no forker: %v", err)
	}
	refusal := error(errcode.New(errcode.CommandInvalidArguments))
	wails.WithForker(service, func(context.Context, ports.ConversationID, int, string) (ports.ConversationSummary, error) {
		return ports.ConversationSummary{}, refusal
	})
	if _, err := service.Fork(ctx, "c1", 0, "x"); !hasCode(err, errcode.CommandInvalidArguments) {
		t.Fatalf("refused: %v", err)
	}
	refusal = fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	_, err := service.Fork(ctx, "nope", 1, "x")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
		t.Fatalf("unknown: %v", err)
	}
	if len(*events) != 0 {
		t.Errorf("events %v", *events)
	}
}
