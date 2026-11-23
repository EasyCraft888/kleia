package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Knowledge index steps (E16-2): the real SQLite index (knowledge.db, in a
// temporary data folder laid out by appdirs), fed with the vectors of the
// fake embedder, as the indexer will feed it.

type knowledgeIndexWorld struct {
	dir     string
	index   *sqlite.Knowledge
	model   ports.EmbeddingModel
	hits    []ports.KnowledgeHit
	err     error
	rebuild bool
}

var kix *knowledgeIndexWorld

func initKnowledgeIndex(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		kix = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if kix != nil {
			_ = kix.index.Close()
			_ = os.RemoveAll(kix.dir)
		}
		return ctx, nil
	})
	world := func() (*knowledgeIndexWorld, error) {
		if kix == nil {
			return nil, errors.New("no knowledge index: the Background opens it")
		}
		return kix, nil
	}
	ref := func(path string) ports.KnowledgeRef { return ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: path} }

	step(sc, `^an empty knowledge index for the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		dir, err := os.MkdirTemp("", "kleia-knowledge-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		dirs := appdirs.In(dir)
		if filepath.Dir(dirs.Knowledge) != dirs.Data || filepath.Base(dirs.Knowledge) != "knowledge.db" {
			return fmt.Errorf("the knowledge index is %s, not knowledge.db in the data folder", dirs.Knowledge)
		}
		idx, err := sqlite.OpenKnowledge(ctx, dirs.Knowledge, nil)
		if err != nil {
			return fmt.Errorf("opening the index: %w", err)
		}
		kix = &knowledgeIndexWorld{dir: dir, index: idx, model: ports.EmbeddingModel{ID: id, Dimensions: dims}}
		if _, err := idx.SetModel(ctx, kix.model); err != nil {
			return fmt.Errorf("model: %w", err)
		}
		if _, err := os.Stat(dirs.Database); !errors.Is(err, os.ErrNotExist) {
			return errors.New("opening the index created the conversations database")
		}
		return nil
	})
	step(sc, `^the file "([^"]+)" is indexed with the chunks:$`, func(ctx context.Context, path string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		var chunks []ports.KnowledgeChunk
		for _, row := range table.Rows {
			t := row.Cells[0].Value
			chunks = append(chunks, ports.KnowledgeChunk{Text: t, Vector: embeddertest.Vector(t, w.model.Dimensions)})
		}
		return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ref(path), Fingerprint: "fp"}, chunks)
	})
	step(sc, `^a chunk of (\d+) values is indexed for the file "([^"]+)"$`, func(ctx context.Context, n int, path string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.err = w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ref(path)},
			[]ports.KnowledgeChunk{{Text: "x", Vector: make([]float32, n)}})
		return nil
	})
	step(sc, `^the file "([^"]+)" is forgotten$`, func(ctx context.Context, path string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.index.Forget(ctx, ref(path))
	})
	step(sc, `^the index is searched for "([^"]+)", (\d+) results at most$`, func(ctx context.Context, q string, limit int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.hits, w.err = w.index.Search(ctx, ports.KnowledgeQuery{Text: q, Vector: embeddertest.Vector(q, w.model.Dimensions), Limit: limit})
		return nil
	})
	step(sc, `^the index is searched by keyword only for "(.*)"$`, func(ctx context.Context, q string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.hits, w.err = w.index.Search(ctx, ports.KnowledgeQuery{Text: q})
		return nil
	})
	step(sc, `^the index is set to the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.rebuild, w.err = w.index.SetModel(ctx, ports.EmbeddingModel{ID: id, Dimensions: dims})
		return w.err
	})

	step(sc, `^the results are, in order:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("search failed: %w", w.err)
		}
		rows := table.Rows[1:]
		if len(w.hits) != len(rows) {
			return fmt.Errorf("%d results, want %d: %+v", len(w.hits), len(rows), w.hits)
		}
		for i, row := range rows {
			h := w.hits[i]
			if h.Ref != row.Cells[0].Value || strconv.Itoa(h.Chunk+1) != row.Cells[1].Value || h.Text != row.Cells[2].Value {
				return fmt.Errorf("result %d is %s #%d %q, want %s #%s %q", i+1, h.Ref, h.Chunk+1, h.Text,
					row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value)
			}
		}
		return nil
	})
	step(sc, `^the search succeeds$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("search failed: %w", w.err)
		}
		return nil
	})
	step(sc, `^no result is found$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil || len(w.hits) != 0 {
			return fmt.Errorf("results %+v, error %w", w.hits, w.err)
		}
		return nil
	})
	step(sc, `^no result comes from "([^"]+)"$`, func(path string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("search failed: %w", w.err)
		}
		for _, h := range w.hits {
			if h.Ref == path {
				return fmt.Errorf("%s is still found: %q", path, h.Text)
			}
		}
		return nil
	})
	step(sc, `^the index lists the sources:$`, func(ctx context.Context, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return err
		}
		rows := table.Rows[1:]
		if len(sources) != len(rows) {
			return fmt.Errorf("%d sources, want %d: %+v", len(sources), len(rows), sources)
		}
		for i, row := range rows {
			if sources[i].Ref != row.Cells[0].Value || strconv.Itoa(sources[i].Chunks) != row.Cells[1].Value {
				return fmt.Errorf("source %d is %s (%d chunks)", i+1, sources[i].Ref, sources[i].Chunks)
			}
		}
		return nil
	})
	step(sc, `^the index lists no source$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		sources, err := w.index.Sources(ctx)
		if err != nil || len(sources) != 0 {
			return fmt.Errorf("sources %+v, error %w", sources, err)
		}
		return nil
	})
	step(sc, `^the index (asks|does not ask) for a rebuild$`, func(verb string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.rebuild != (verb == "asks") {
			return fmt.Errorf("rebuild %v", w.rebuild)
		}
		return nil
	})
	step(sc, `^the index reports the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		m, err := w.index.Model(ctx)
		if err != nil {
			return err
		}
		if m != (ports.EmbeddingModel{ID: id, Dimensions: dims}) {
			return fmt.Errorf("model %+v", m)
		}
		return nil
	})
	step(sc, `^indexing fails because the vectors come from another model$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, ports.ErrKnowledgeModelMismatch) {
			return fmt.Errorf("error %w, want a model mismatch", w.err)
		}
		return nil
	})
}
