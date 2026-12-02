package wails_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestMemoryListAndDelete(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	at := time.Date(2026, 11, 21, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	id, err := store.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance", CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	service := wails.NewMemoryService(store)
	list, err := service.List(ctx)
	want := wails.MemoryView{ID: string(id), Text: "Paul heads finance", CreatedAt: "2026-11-21T08:30:00Z"}
	if err != nil || len(list) != 1 || list[0] != want {
		t.Fatalf("list = %+v, %v; want %+v", list, err, want)
	}
	if err := service.Delete(ctx, string(id)); err != nil {
		t.Fatal(err)
	}
	err = service.Delete(ctx, string(id))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.MemoryNotFound || coded.Params["id"] != string(id) {
		t.Fatalf("deleting again: %v", err)
	}
	if list, err := service.List(ctx); err != nil || len(list) != 0 {
		t.Errorf("list after delete = %+v, %v", list, err)
	}
}

type brokenMemories struct{ ports.MemoryStore }

func (brokenMemories) ListMemories(context.Context, ports.ProjectFilter) ([]ports.Memory, error) {
	return nil, errors.New("disk full")
}

func (brokenMemories) DeleteMemory(context.Context, ports.MemoryID) error {
	return errors.New("disk full")
}

func TestMemoryFailuresAreCodes(t *testing.T) {
	service := wails.NewMemoryService(brokenMemories{})
	if _, err := service.List(context.Background()); wails.Classify(err).Code != errcode.Internal || err.Error() != "internal" {
		t.Errorf("list: %v", err)
	}
	if err := service.Delete(context.Background(), "1"); wails.Classify(err).Code != errcode.Internal || err.Error() != "internal" {
		t.Errorf("delete: %v", err)
	}
}

// Every write that succeeds tells the views; a failed one does not.
func TestNotifyingMemories(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	count := 0
	memories := wails.NotifyingMemories(store, func() { count++ })
	id, err := memories.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance"})
	if err != nil || count != 1 {
		t.Fatalf("save: %v, %d", err, count)
	}
	if err := memories.MoveMemory(ctx, id, "p1"); err != nil || count != 2 {
		t.Fatalf("move: %v, %d", err, count)
	}
	if err := memories.DeleteMemory(ctx, id); err != nil || count != 3 {
		t.Fatalf("delete: %v, %d", err, count)
	}
	if err := memories.DeleteMemory(ctx, id); err == nil || count != 3 {
		t.Fatalf("a failed delete: %v, %d", err, count)
	}
	if _, err := wails.NotifyingMemories(store, nil).SaveMemory(ctx, ports.Memory{Text: "x"}); err != nil {
		t.Fatalf("without a listener: %v", err)
	}
}
