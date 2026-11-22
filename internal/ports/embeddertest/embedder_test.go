package embeddertest_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func TestDeterministicVectors(t *testing.T) {
	e := embeddertest.New(ports.EmbeddingModel{})
	if e.Model() != embeddertest.DefaultModel {
		t.Fatalf("model %+v, want the default", e.Model())
	}
	a, err := e.Embed(context.Background(), ports.EmbedDocument, []string{"Quarterly budget", "Holiday photos"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.Embed(context.Background(), ports.EmbedQuery, []string{"quarterly BUDGET"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 2 || len(a[0]) != 64 {
		t.Fatalf("got %d vectors of %d values", len(a), len(a[0]))
	}
	if s := embeddertest.Cosine(a[0], b[0]); s < 0.999 {
		t.Errorf("same words, similarity %f", s)
	}
	if embeddertest.Cosine(a[0], b[0]) <= embeddertest.Cosine(a[1], b[0]) {
		t.Error("the query is not closer to the text that shares its words")
	}
	if n := e.Embedded(); n != 3 {
		t.Errorf("embedded %d texts, want 3", n)
	}
	calls := e.Calls()
	if len(calls) != 2 || calls[1].Purpose != ports.EmbedQuery || calls[1].Texts[0] != "quarterly BUDGET" {
		t.Errorf("calls %+v", calls)
	}
}

func TestAccentsAndEmptyText(t *testing.T) {
	if w := embeddertest.Words("Comité, d'été!"); len(w) != 3 || w[0] != "comite" || w[2] != "ete" {
		t.Errorf("words %q", w)
	}
	v := embeddertest.Vector("  ", 8)
	if embeddertest.Cosine(v, v) != 0 {
		t.Error("the zero vector has no similarity")
	}
}

func TestFailAndCancel(t *testing.T) {
	e := embeddertest.New(ports.EmbeddingModel{ID: "m", Dimensions: 4})
	e.Fail(ports.ErrEmbeddingUnavailable)
	if _, err := e.Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("err %v", err)
	}
	e.Fail(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Embed(ctx, ports.EmbedDocument, []string{"x"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if v, err := e.Embed(context.Background(), ports.EmbedDocument, nil); err != nil || len(v) != 0 {
		t.Fatalf("empty batch: %v %v", v, err)
	}
}
