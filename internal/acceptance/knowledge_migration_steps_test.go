package acceptance_test

import (
	"context"
	"database/sql"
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

// Migration of knowledge.db (E23-2): a database written by the first
// schema of E16-2, laid out by hand as that version left it, is opened by
// the current index.

// knowledgeSchemaV1 is the schema of knowledge.db before the chunk
// metadata, as its first migration created it.
const knowledgeSchemaV1 = `
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL);
INSERT INTO schema_migrations (version, name, applied_at) VALUES (1, 'knowledge', 0);
CREATE TABLE knowledge_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE knowledge_sources (
	id INTEGER PRIMARY KEY, kind TEXT NOT NULL, ref TEXT NOT NULL,
	fingerprint TEXT NOT NULL DEFAULT '', indexed_at INTEGER NOT NULL, UNIQUE (kind, ref)
);
CREATE TABLE knowledge_chunks (
	id INTEGER PRIMARY KEY,
	source_id INTEGER NOT NULL REFERENCES knowledge_sources (id) ON DELETE CASCADE,
	ord INTEGER NOT NULL, text TEXT NOT NULL, model TEXT NOT NULL, dimensions INTEGER NOT NULL
);
CREATE INDEX knowledge_chunks_source ON knowledge_chunks (source_id, ord);
CREATE VIRTUAL TABLE knowledge_fts USING fts5(
	text, content = 'knowledge_chunks', content_rowid = 'id', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER knowledge_fts_insert AFTER INSERT ON knowledge_chunks BEGIN
	INSERT INTO knowledge_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER knowledge_fts_delete AFTER DELETE ON knowledge_chunks BEGIN
	INSERT INTO knowledge_fts (knowledge_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
`

func initKnowledgeMigration(sc *godog.ScenarioContext) {
	step(sc, `^a knowledge\.db written before the chunk metadata, for the model "([^"]+)" with (\d+) dimensions, holding the file "([^"]+)" with the chunk "([^"]+)"$`,
		func(ctx context.Context, model string, dims int, path, text string) error {
			dir, err := os.MkdirTemp("", "kleia-knowledge-")
			if err != nil {
				return fmt.Errorf("temporary folder: %w", err)
			}
			kix = &knowledgeIndexWorld{dir: dir, model: ports.EmbeddingModel{ID: model, Dimensions: dims}}
			dbPath := appdirs.In(dir).Knowledge
			if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
				return fmt.Errorf("data folder: %w", err)
			}
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				return fmt.Errorf("opening the old database: %w", err)
			}
			defer func() { _ = db.Close() }()
			stmts := []struct {
				q    string
				args []any
			}{
				{q: knowledgeSchemaV1},
				{q: fmt.Sprintf(`CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding int8[%d])`, dims)},
				{q: `INSERT INTO knowledge_meta (key, value) VALUES ('model', ?), ('dimensions', ?)`, args: []any{model, strconv.Itoa(dims)}},
				{q: `INSERT INTO knowledge_sources (id, kind, ref, fingerprint, indexed_at) VALUES (1, 'file', ?, 'fp', 0)`, args: []any{path}},
				{q: `INSERT INTO knowledge_chunks (id, source_id, ord, text, model, dimensions) VALUES (1, 1, 0, ?, ?, ?)`, args: []any{text, model, dims}},
				{q: `INSERT INTO chunks_vec (rowid, embedding) VALUES (1, vec_quantize_int8(vec_f32(?), 'unit'))`, args: []any{vectorJSON(embeddertest.Vector(text, dims))}},
			}
			for _, s := range stmts {
				if _, err := db.ExecContext(ctx, s.q, s.args...); err != nil {
					return fmt.Errorf("writing the old database: %w", err)
				}
			}
			return nil
		})
	step(sc, `^the knowledge index is opened on it$`, func(ctx context.Context) error {
		if kix == nil {
			return fmt.Errorf("no old database: the Given writes it")
		}
		idx, err := sqlite.OpenKnowledge(ctx, appdirs.In(kix.dir).Knowledge, nil)
		if err != nil {
			return fmt.Errorf("opening the index: %w", err)
		}
		kix.index = idx
		kix.closers = append(kix.closers, idx.Close)
		return nil
	})
}

// vectorJSON is a vector as vec_f32 reads it from text.
func vectorJSON(v []float32) string {
	b := []byte{'['}
	for i, x := range v {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendFloat(b, float64(x), 'g', -1, 32)
	}
	return string(append(b, ']'))
}
