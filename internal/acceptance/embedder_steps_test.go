package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Embedder port steps (E16-1): the contract of ports.Embedder, played on
// the deterministic fake of the tests (embeddertest).

// embedderWorld is the state of an embedder scenario.
type embedderWorld struct {
	embedder *embeddertest.Embedder
	docs     []string    // the last documents embedded
	vectors  [][]float32 // the vectors of the last documents
	queries  [][]float32 // the vectors of the queries, in order
	err      error       // the last failure
}

var emb *embedderWorld

func initEmbedder(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		emb = nil
		return ctx, nil
	})
	world := func() (*embedderWorld, error) {
		if emb == nil {
			return nil, errors.New("no embedder: the Background builds it")
		}
		return emb, nil
	}

	step(sc, `^an embedder for the model "([^"]+)" with (\d+) dimensions$`, func(id string, dims int) {
		emb = &embedderWorld{embedder: embeddertest.New(ports.EmbeddingModel{ID: id, Dimensions: dims})}
	})
	step(sc, `^the embedder cannot answer$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.embedder.Fail(ports.ErrEmbeddingUnavailable)
		return nil
	})

	embedDocs := func(docs []string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.docs = docs
		w.vectors, w.err = w.embedder.Embed(context.Background(), ports.EmbedDocument, docs)
		return nil
	}
	step(sc, `^the embedder embeds these documents:$`, func(table *godog.Table) error {
		var docs []string
		for _, row := range table.Rows {
			docs = append(docs, row.Cells[0].Value)
		}
		return embedDocs(docs)
	})
	step(sc, `^the embedder embeds no document$`, func() error { return embedDocs(nil) })
	embedQuery := func(q string) error {
		w, err := world()
		if err != nil {
			return err
		}
		v, embedErr := w.embedder.Embed(context.Background(), ports.EmbedQuery, []string{q})
		if w.err = embedErr; embedErr == nil {
			w.queries = append(w.queries, v[0])
		}
		return nil
	}
	step(sc, `^the embedder embeds the query "([^"]*)"$`, embedQuery)
	step(sc, `^the embedder embeds the query "([^"]*)" twice$`, func(q string) error {
		if err := embedQuery(q); err != nil {
			return err
		}
		return embedQuery(q)
	})

	step(sc, `^it returns (\d+) vectors?(?: of (\d+) values)?$`, func(n int, dims string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("embedding failed: %w", w.err)
		}
		if len(w.vectors) != n {
			return fmt.Errorf("%d vectors, want %d", len(w.vectors), n)
		}
		for i, v := range w.vectors {
			if dims != "" && fmt.Sprint(len(v)) != dims {
				return fmt.Errorf("vector %d has %d values, want %s", i+1, len(v), dims)
			}
		}
		return nil
	})
	step(sc, `^vector (\d+) is the vector of "([^"]+)"$`, func(i int, text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if i < 1 || i > len(w.vectors) {
			return fmt.Errorf("no vector %d", i)
		}
		if !slices.Equal(w.vectors[i-1], embeddertest.Vector(text, w.embedder.Model().Dimensions)) {
			return fmt.Errorf("vector %d is not the vector of %q", i, text)
		}
		return nil
	})
	step(sc, `^the embedder names the model "([^"]+)" with (\d+) dimensions$`, func(id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.embedder.Model(); got != (ports.EmbeddingModel{ID: id, Dimensions: dims}) {
			return fmt.Errorf("model %+v", got)
		}
		return nil
	})
	step(sc, `^both vectors are identical$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.queries) != 2 || !slices.Equal(w.queries[0], w.queries[1]) {
			return errors.New("the two vectors differ")
		}
		return nil
	})
	step(sc, `^the vector of "([^"]+)" is identical to them$`, func(text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		v, err := w.embedder.Embed(context.Background(), ports.EmbedQuery, []string{text})
		if err != nil {
			return err
		}
		if !slices.Equal(v[0], w.queries[0]) {
			return fmt.Errorf("the vector of %q differs", text)
		}
		return nil
	})
	step(sc, `^the query is closer to "([^"]+)" than to "([^"]+)"$`, func(near, far string) error {
		w, err := world()
		if err != nil {
			return err
		}
		i, j := slices.Index(w.docs, near), slices.Index(w.docs, far)
		if i < 0 || j < 0 || len(w.queries) == 0 {
			return errors.New("documents or query missing")
		}
		q := w.queries[len(w.queries)-1]
		if a, b := embeddertest.Cosine(q, w.vectors[i]), embeddertest.Cosine(q, w.vectors[j]); a <= b {
			return fmt.Errorf("similarity %.3f to %q, %.3f to %q", a, near, b, far)
		}
		return nil
	})
	step(sc, `^the embedder received a "([^"]+)" batch of (\d+) texts?, then a "([^"]+)" batch of (\d+) texts?$`,
		func(p1 string, n1 int, p2 string, n2 int) error {
			w, err := world()
			if err != nil {
				return err
			}
			calls := w.embedder.Calls()
			if len(calls) != 2 ||
				calls[0].Purpose.String() != p1 || len(calls[0].Texts) != n1 ||
				calls[1].Purpose.String() != p2 || len(calls[1].Texts) != n2 {
				return fmt.Errorf("batches %+v", calls)
			}
			return nil
		})
	step(sc, `^the embedding fails as unavailable$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, ports.ErrEmbeddingUnavailable) {
			return fmt.Errorf("failure %w, want unavailable", w.err)
		}
		return nil
	})
}
