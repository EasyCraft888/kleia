package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.MemoryStore = (*Store)(nil)

func memoryTexts(list []ports.Memory) []string {
	out := make([]string, len(list))
	for i, memory := range list {
		out[i] = memory.Text
	}
	return out
}

func saveMemories(t *testing.T, store *Store, when time.Time, texts ...string) []ports.MemoryID {
	t.Helper()
	ids := make([]ports.MemoryID, 0, len(texts))
	for i, text := range texts {
		id, err := store.SaveMemory(context.Background(), ports.Memory{Text: text, CreatedAt: when.Add(time.Duration(i) * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestSaveMemoryIsIdempotent(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 9, 30, 0, 0, time.UTC)
	first := saveMemories(t, store, when, "Paul is the head of the finance team", "Claire lives in Lyon")
	again, err := store.SaveMemory(ctx, ports.Memory{Text: "Paul is the head of the finance team", CreatedAt: when.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if again != first[0] || first[0] == first[1] || first[0] == "" {
		t.Errorf("ids %v, then %q for the same text", first, again)
	}
	list, err := store.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		t.Fatal(err)
	}
	if got := memoryTexts(list); !slices.Equal(got, []string{"Claire lives in Lyon", "Paul is the head of the finance team"}) {
		t.Errorf("list = %q, want the most recent first, once each", got)
	}
	if !list[1].CreatedAt.Equal(when) || list[1].ID != first[0] {
		t.Errorf("the first save is kept: %+v", list[1])
	}
}

func TestSearchMemories(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 9, 30, 0, 0, time.UTC)
	saveMemories(t, store, when,
		"Claire prefers the Comité meetings on Monday",
		"Paul is the head of the finance team",
		"The comité meets in room 4",
		"Claire's comité comité comité",
	)
	for name, testCase := range map[string]struct {
		query string
		limit int
		want  []string
	}{
		"accents and case":  {"COMITE monday", 5, []string{"Claire prefers the Comité meetings on Monday"}},
		"prefix of a word":  {"fin", 5, []string{"Paul is the head of the finance team"}},
		"ranked by bm25":    {"comite", 5, []string{"Claire's comité comité comité", "The comité meets in room 4", "Claire prefers the Comité meetings on Monday"}},
		"limit":             {"comite", 1, []string{"Claire's comité comité comité"}},
		"no match":          {"holidays", 5, nil},
		"no word":           {"  *() ", 5, nil},
		"no limit":          {"comite", 0, nil},
		"fts syntax inert":  {`"Paul" OR`, 5, nil},
		"every word needed": {"paul claire", 5, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := store.SearchMemories(ctx, testCase.query, testCase.limit, ports.AnyProject)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(memoryTexts(got), testCase.want) {
				t.Errorf("SearchMemories(%q, %d) = %q, want %q", testCase.query, testCase.limit, memoryTexts(got), testCase.want)
			}
		})
	}
}

func TestDeleteMemory(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	ids := saveMemories(t, store, time.Date(2026, 11, 21, 9, 30, 0, 0, time.UTC), "Claire lives in Lyon", "Paul heads finance")
	if err := store.DeleteMemory(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	found, err := store.SearchMemories(ctx, "lyon", 5, ports.AnyProject)
	if err != nil || len(found) != 0 {
		t.Errorf("a deleted memory is still found: %v, %v", found, err)
	}
	for _, id := range []ports.MemoryID{ids[0], "999", "not-a-number"} {
		if err := store.DeleteMemory(ctx, id); !errors.Is(err, ports.ErrMemoryNotFound) {
			t.Errorf("DeleteMemory(%q) = %v, want ErrMemoryNotFound", id, err)
		}
	}
	list, err := store.ListMemories(ctx, ports.AnyProject)
	if err != nil || !slices.Equal(memoryTexts(list), []string{"Paul heads finance"}) {
		t.Errorf("list = %q, %v", memoryTexts(list), err)
	}
}

func TestMemoriesOnAClosedStore(t *testing.T) {
	store, _ := openTest(t)
	_ = store.Close()
	ctx := context.Background()
	if _, err := store.SaveMemory(ctx, ports.Memory{Text: "x"}); err == nil {
		t.Error("SaveMemory on a closed store")
	}
	if _, err := store.SearchMemories(ctx, "x", 5, ports.AnyProject); err == nil {
		t.Error("SearchMemories on a closed store")
	}
	if _, err := store.ListMemories(ctx, ports.AnyProject); err == nil {
		t.Error("ListMemories on a closed store")
	}
	if err := store.DeleteMemory(ctx, "1"); err == nil {
		t.Error("DeleteMemory on a closed store")
	}
}
