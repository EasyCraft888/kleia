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

// Knowledge index steps (E16-2), fed with the vectors of the fake embedder,
// as the indexer will feed them. They are the contract of every
// ports.KnowledgeIndex: TestFeatures runs them on the real SQLite index
// (knowledge.db, in a temporary data folder laid out by appdirs),
// TestKnowledgeIndexContractOnQdrant runs the same scenarios on the Qdrant
// index (E38-11), against the fake Qdrant server.

type knowledgeIndexWorld struct {
	dir     string // the data folder of the scenario
	index   ports.KnowledgeIndex
	closers []func() error
	model   ports.EmbeddingModel
	hits    []ports.KnowledgeHit
	err     error
	rebuild bool

	// qdrant is the Qdrant server of the scenario, nil on the SQLite store
	// and on a real server.
	qdrant *qdrantFake
	// qdrantRig is what the Qdrant index was opened with, to open it again.
	qdrantRig qdrantRig
	// mark is the number of requests the Qdrant server had received when
	// the scenario's last action began.
	mark int
}

// knowledgeStore opens an empty index for the Background, in the world's
// data folder, and appends to w.closers what releases it.
type knowledgeStore func(ctx context.Context, w *knowledgeIndexWorld) error

var kix *knowledgeIndexWorld

// begin marks the start of an action: the requests the Qdrant server
// receives from now on are the action's.
func (w *knowledgeIndexWorld) begin() {
	if w.qdrant != nil {
		w.mark = w.qdrant.count()
	}
}

// openSQLiteKnowledge is the SQLite store of E16-2: knowledge.db in the data
// folder, apart from the conversations database.
func openSQLiteKnowledge(ctx context.Context, w *knowledgeIndexWorld) error {
	dirs := appdirs.In(w.dir)
	if filepath.Dir(dirs.Knowledge) != dirs.Data || filepath.Base(dirs.Knowledge) != "knowledge.db" {
		return fmt.Errorf("the knowledge index is %s, not knowledge.db in the data folder", dirs.Knowledge)
	}
	idx, err := sqlite.OpenKnowledge(ctx, dirs.Knowledge, nil)
	if err != nil {
		return fmt.Errorf("opening the index: %w", err)
	}
	w.index = idx
	w.closers = append(w.closers, idx.Close)
	if _, err := os.Stat(dirs.Database); !errors.Is(err, os.ErrNotExist) {
		return errors.New("opening the index created the conversations database")
	}
	return nil
}

func initKnowledgeIndex(sc *godog.ScenarioContext) { initKnowledgeIndexOn(sc, openSQLiteKnowledge) }

// openKnowledgeWorld creates the scenario's data folder and opens the index
// of the model on store.
func openKnowledgeWorld(ctx context.Context, store knowledgeStore, m ports.EmbeddingModel) error {
	dir, err := os.MkdirTemp("", "kleia-knowledge-")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	kix = &knowledgeIndexWorld{dir: dir, model: m}
	if err := store(ctx, kix); err != nil {
		return err
	}
	if _, err := kix.index.SetModel(ctx, kix.model); err != nil {
		return fmt.Errorf("model: %w", err)
	}
	return nil
}

// closeKnowledgeWorld releases the scenario's index, its server and its
// data folder.
func closeKnowledgeWorld() {
	if kix == nil {
		return
	}
	for i := len(kix.closers) - 1; i >= 0; i-- {
		_ = kix.closers[i]()
	}
	_ = os.RemoveAll(kix.dir)
	kix = nil
}

// initKnowledgeIndexOn registers the contract steps on store.
func initKnowledgeIndexOn(sc *godog.ScenarioContext, store knowledgeStore) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		kix = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		closeKnowledgeWorld()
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
		return openKnowledgeWorld(ctx, store, ports.EmbeddingModel{ID: id, Dimensions: dims})
	})
	step(sc, `^the (file|note) "([^"]+)" is indexed with the chunks:$`, func(ctx context.Context, kind, path string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		var chunks []ports.KnowledgeChunk
		for _, row := range table.Rows {
			t := row.Cells[0].Value
			chunks = append(chunks, ports.KnowledgeChunk{Text: t, Vector: embeddertest.Vector(t, w.model.Dimensions)})
		}
		w.begin()
		return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: kind, Ref: path}, Fingerprint: "fp"}, chunks)
	})
	initFilteredIndex(sc, world)
	step(sc, `^a chunk of (\d+) values is indexed for the file "([^"]+)"$`, func(ctx context.Context, n int, path string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		w.err = w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ref(path)},
			[]ports.KnowledgeChunk{{Text: "x", Vector: make([]float32, n)}})
		return nil
	})
	step(sc, `^the file "([^"]+)" is forgotten$`, func(ctx context.Context, path string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		return w.index.Forget(ctx, ref(path))
	})
	step(sc, `^the index is searched for "([^"]+)", (\d+) results at most$`, func(ctx context.Context, q string, limit int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		w.hits, w.err = w.index.Search(ctx, ports.KnowledgeQuery{Text: q, Vector: embeddertest.Vector(q, w.model.Dimensions), Limit: limit})
		return nil
	})
	step(sc, `^the index is searched by keyword only for "(.*)"$`, func(ctx context.Context, q string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		w.hits, w.err = w.index.Search(ctx, ports.KnowledgeQuery{Text: q})
		return nil
	})
	step(sc, `^the index is set to the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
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
