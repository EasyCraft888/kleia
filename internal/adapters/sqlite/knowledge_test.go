package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

const dimensions = 64

var testModel = ports.EmbeddingModel{ID: "fake", Dimensions: dimensions}

func openKnowledge(t *testing.T, path string) *sqlite.Knowledge {
	t.Helper()
	if path == "" {
		path = filepath.Join(t.TempDir(), "knowledge.db")
	}
	when := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	knowledge, err := sqlite.OpenKnowledge(context.Background(), path, func() time.Time { return when })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = knowledge.Close() })
	return knowledge
}

func chunks(texts ...string) []ports.KnowledgeChunk {
	out := make([]ports.KnowledgeChunk, len(texts))
	for i, text := range texts {
		out[i] = ports.KnowledgeChunk{Text: text, Vector: embeddertest.Vector(text, dimensions)}
	}
	return out
}

func file(ref string) ports.KnowledgeSource {
	return ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: ref}, Fingerprint: "fp-" + ref}
}

func setModel(t *testing.T, knowledge *sqlite.Knowledge, model ports.EmbeddingModel) bool {
	t.Helper()
	rebuild, err := knowledge.SetModel(context.Background(), model)
	if err != nil {
		t.Fatal(err)
	}
	return rebuild
}

func TestKnowledgeHybridSearch(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	if !setModel(t, knowledge, testModel) {
		t.Fatal("a first model must ask for a build")
	}
	if setModel(t, knowledge, testModel) {
		t.Fatal("the same model must not ask for a rebuild")
	}
	if err := knowledge.Upsert(ctx, file("/docs/budget.md"), chunks("Quarterly budget review for the finance team", "Travel expenses")); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.Upsert(ctx, file("/docs/holiday.md"), chunks("Holiday photos from Lyon", "Comité des fêtes")); err != nil {
		t.Fatal(err)
	}

	query := "budget of the finance team"
	hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: query, Vector: embeddertest.Vector(query, dimensions), Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].Ref != "/docs/budget.md" || hits[0].Chunk != 0 || hits[0].Kind != ports.KnowledgeFile {
		t.Fatalf("hits %+v", hits)
	}
	if hits[0].Score <= hits[1].Score {
		t.Errorf("scores not decreasing: %+v", hits)
	}

	// Keyword only, whatever the accents.
	hits, err = knowledge.Search(ctx, ports.KnowledgeQuery{Text: "comite"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Text != "Comité des fêtes" || hits[0].Chunk != 1 {
		t.Fatalf("keyword hits %+v", hits)
	}

	// Vector only.
	hits, err = knowledge.Search(ctx, ports.KnowledgeQuery{Vector: embeddertest.Vector("photos Lyon holiday", dimensions), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Text != "Holiday photos from Lyon" {
		t.Fatalf("vector hits %+v", hits)
	}
}

func TestKnowledgeInputIsNeverFTSSyntax(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	setModel(t, knowledge, testModel)
	if err := knowledge.Upsert(ctx, file("/a.md"), chunks("NOT a column: text")); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`"unbalanced`, `text:NOT`, `a* AND NEAR(`, `-`, `^`, `***`} {
		if _, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: query}); err != nil {
			t.Errorf("%q: %v", query, err)
		}
	}
	hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: "NOT"})
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if hits, _ := knowledge.Search(ctx, ports.KnowledgeQuery{}); hits != nil {
		t.Errorf("empty query: %+v", hits)
	}
}

func TestKnowledgeUpsertReplacesAndForgetRemoves(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	setModel(t, knowledge, testModel)
	if err := knowledge.Upsert(ctx, file("/a.md"), chunks("old budget", "old travel")); err != nil {
		t.Fatal(err)
	}
	source := file("/a.md")
	source.Fingerprint = "v2"
	if err := knowledge.Upsert(ctx, source, chunks("new agenda")); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.Upsert(ctx, file("/empty.md"), nil); err != nil {
		t.Fatal(err)
	}
	sources, err := knowledge.Sources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 || sources[0].Ref != "/a.md" || sources[0].Chunks != 1 || sources[0].Fingerprint != "v2" ||
		sources[1].Chunks != 0 || sources[0].IndexedAt.IsZero() {
		t.Fatalf("sources %+v", sources)
	}
	if hits, _ := knowledge.Search(ctx, ports.KnowledgeQuery{Text: "budget", Vector: embeddertest.Vector("old budget", dimensions)}); len(hits) != 1 || hits[0].Text != "new agenda" {
		t.Fatalf("the old chunks are still found: %+v", hits)
	}

	if err := knowledge.Forget(ctx, source.KnowledgeRef); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/unknown"}); err != nil {
		t.Fatal(err)
	}
	hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: "agenda", Vector: embeddertest.Vector("new agenda", dimensions)})
	if err != nil || len(hits) != 0 {
		t.Fatalf("a forgotten source is still found: %+v %v", hits, err)
	}
	if count := sqlite.CountVectors(t, knowledge); count != 0 {
		t.Errorf("%d vectors left", count)
	}
}

func TestKnowledgeModelChangeEmptiesTheIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "knowledge.db")
	knowledge := openKnowledge(t, path)
	if model, err := knowledge.Model(ctx); err != nil || model != (ports.EmbeddingModel{}) {
		t.Fatalf("model before any: %+v %v", model, err)
	}
	if err := knowledge.Upsert(ctx, file("/a.md"), chunks("x")); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("upsert with no model: %v", err)
	}
	if hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Vector: make([]float32, dimensions)}); err != nil || hits != nil {
		t.Fatalf("search with no model: %v %v", hits, err)
	}
	setModel(t, knowledge, testModel)
	if err := knowledge.Upsert(ctx, file("/a.md"), chunks("budget")); err != nil {
		t.Fatal(err)
	}
	if _, err := knowledge.Search(ctx, ports.KnowledgeQuery{Vector: make([]float32, 8)}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("query of other dimensions: %v", err)
	}
	if err := knowledge.Upsert(ctx, file("/b.md"), []ports.KnowledgeChunk{{Text: "x", Vector: make([]float32, 8)}}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("chunk of other dimensions: %v", err)
	}
	if _, err := knowledge.SetModel(ctx, ports.EmbeddingModel{ID: "bad"}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("model without dimensions: %v", err)
	}

	other := ports.EmbeddingModel{ID: "other", Dimensions: 16}
	if !setModel(t, knowledge, other) {
		t.Fatal("a model change must ask for a rebuild")
	}
	if sources, _ := knowledge.Sources(ctx); len(sources) != 0 {
		t.Fatalf("sources kept across a model change: %+v", sources)
	}
	if err := knowledge.Upsert(ctx, file("/a.md"), []ports.KnowledgeChunk{{Text: "budget", Vector: embeddertest.Vector("budget", 16)}}); err != nil {
		t.Fatal(err)
	}
	_ = knowledge.Close()

	// The model survives a restart.
	knowledge = openKnowledge(t, path)
	if model, _ := knowledge.Model(ctx); model != other {
		t.Fatalf("model after a restart: %+v", model)
	}
	if hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Vector: embeddertest.Vector("budget", 16)}); err != nil || len(hits) != 1 {
		t.Fatalf("hits after a restart: %+v %v", hits, err)
	}
}

func TestKnowledgeLimits(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	setModel(t, knowledge, testModel)
	var texts []string
	for i := range 60 {
		texts = append(texts, "budget line "+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	if err := knowledge.Upsert(ctx, file("/big.md"), chunks(texts...)); err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[int]int{0: ports.KnowledgeDefaultResults, 3: 3, 500: ports.KnowledgeMaxResults} {
		hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: "budget", Vector: embeddertest.Vector("budget", dimensions), Limit: limit})
		if err != nil || len(hits) != want {
			t.Errorf("limit %d: %d hits, want %d (%v)", limit, len(hits), want, err)
		}
	}
}

func TestKnowledgeClosedDatabaseFails(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	setModel(t, knowledge, testModel)
	_ = knowledge.Close()
	if _, err := knowledge.Model(ctx); err == nil {
		t.Error("model of a closed index")
	}
	if _, err := knowledge.SetModel(ctx, testModel); err == nil {
		t.Error("set model of a closed index")
	}
	if err := knowledge.Upsert(ctx, file("/a.md"), nil); err == nil {
		t.Error("upsert into a closed index")
	}
	if err := knowledge.Forget(ctx, ports.KnowledgeRef{}); err == nil {
		t.Error("forget in a closed index")
	}
	if _, err := knowledge.Sources(ctx); err == nil {
		t.Error("sources of a closed index")
	}
	if _, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: "x"}); err == nil {
		t.Error("search of a closed index")
	}
	if err := knowledge.Close(); err != nil {
		t.Errorf("closing twice: %v", err)
	}
}

// The references a clause excludes (ADR 0066) are left out of both lists
// before fusion: the best match of an excluded source is never returned.
func TestKnowledgeExceptRefs(t *testing.T) {
	ctx := context.Background()
	knowledge := openKnowledge(t, "")
	setModel(t, knowledge, testModel)
	conversation := func(ref string) ports.KnowledgeSource {
		return ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeConversation, Ref: ref}, Fingerprint: "fp-" + ref}
	}
	if err := knowledge.Upsert(ctx, conversation("current"), chunks("hotel in Lisbon")); err != nil {
		t.Fatal(err)
	}
	if err := knowledge.Upsert(ctx, conversation("past"), chunks("the hotel in Lisbon is booked")); err != nil {
		t.Fatal(err)
	}
	query := "hotel in Lisbon"
	hits, err := knowledge.Search(ctx, ports.KnowledgeQuery{Text: query, Vector: embeddertest.Vector(query, dimensions), Filter: &ports.KnowledgeFilter{
		Clauses: []ports.KnowledgeClause{{Kind: ports.KnowledgeConversation, ExceptRefs: []string{"current"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Ref != "past" {
		t.Fatalf("hits %+v, want the past conversation only", hits)
	}
}
