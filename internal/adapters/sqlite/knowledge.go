package sqlite

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite/vec" // sqlite-vec: the vec0 table and the vec_* functions

	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeMigrations: the knowledge index has its own database
// (knowledge.db), derived from the user's sources and rebuildable at will
// (ADR 0014). The vector table is not created here: its size depends on the
// embedding model, so SetModel creates it (chunks_vec).
var knowledgeMigrations = []migration{
	{name: "knowledge", sql: `
CREATE TABLE knowledge_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE knowledge_sources (
	id          INTEGER PRIMARY KEY,
	kind        TEXT    NOT NULL,
	ref         TEXT    NOT NULL,
	fingerprint TEXT    NOT NULL DEFAULT '',
	indexed_at  INTEGER NOT NULL,
	UNIQUE (kind, ref)
);
-- One row per chunk, with the model and the dimensions of its vector.
CREATE TABLE knowledge_chunks (
	id         INTEGER PRIMARY KEY,
	source_id  INTEGER NOT NULL REFERENCES knowledge_sources (id) ON DELETE CASCADE,
	ord        INTEGER NOT NULL,
	text       TEXT    NOT NULL,
	model      TEXT    NOT NULL,
	dimensions INTEGER NOT NULL
);
CREATE INDEX knowledge_chunks_source ON knowledge_chunks (source_id, ord);
-- Keyword index, with the tokenizer of the conversation search: "comite"
-- finds "Comité". It does not store the text (external content); triggers
-- keep it up to date.
CREATE VIRTUAL TABLE knowledge_fts USING fts5(
	text, content = 'knowledge_chunks', content_rowid = 'id', tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER knowledge_fts_insert AFTER INSERT ON knowledge_chunks BEGIN
	INSERT INTO knowledge_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER knowledge_fts_delete AFTER DELETE ON knowledge_chunks BEGIN
	INSERT INTO knowledge_fts (knowledge_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
`},
	{name: "chunk metadata", sql: `
-- What a chunk's source tells of it (ADR 0064), filtered on at search time:
-- empty when unknown; at is the content's date in Unix seconds, NULL when
-- unknown. The chunks indexed before keep their rows.
ALTER TABLE knowledge_chunks ADD COLUMN account TEXT NOT NULL DEFAULT '';
ALTER TABLE knowledge_chunks ADD COLUMN folder TEXT NOT NULL DEFAULT '';
ALTER TABLE knowledge_chunks ADD COLUMN sender TEXT NOT NULL DEFAULT '';
ALTER TABLE knowledge_chunks ADD COLUMN at INTEGER;
`},
	{name: "chunk page", sql: `
-- The 1-based page of a chunk of a paged document, 0 for none (ADR 0066).
ALTER TABLE knowledge_chunks ADD COLUMN page INTEGER NOT NULL DEFAULT 0;
`},
	{name: "chunk chapter", sql: `
-- The title of the chapter of a chunk of a book, '' for none (ADR 0067).
ALTER TABLE knowledge_chunks ADD COLUMN chapter TEXT NOT NULL DEFAULT '';
`},
	{name: "email metadata", sql: `
-- A mail has several folders (Gmail labels, ADR 0068): folders is a JSON
-- array of them, sender_domain the domain of the sender; senders are
-- lowercase, as the rules compare them. The chunks indexed before keep
-- their folder and get their sender's domain.
ALTER TABLE knowledge_chunks ADD COLUMN folders TEXT NOT NULL DEFAULT '[]';
ALTER TABLE knowledge_chunks ADD COLUMN sender_domain TEXT NOT NULL DEFAULT '';
UPDATE knowledge_chunks SET folders = json_array(folder) WHERE folder <> '';
UPDATE knowledge_chunks SET sender = lower(sender);
UPDATE knowledge_chunks SET sender_domain = lower(substr(sender, instr(sender, '@') + 1)) WHERE instr(sender, '@') > 0;
ALTER TABLE knowledge_chunks DROP COLUMN folder;
`},
	// Version 6 (E30-7, ADR 0082).
	{name: "chunk project", sql: `
-- The project a note or a memory is attached to, '' for none: a project
-- conversation searches only its own. The chunks indexed before have none,
-- and the feeds re-index an item whose project changed.
ALTER TABLE knowledge_chunks ADD COLUMN project TEXT NOT NULL DEFAULT '';
`},
}

// rrfK is the constant of Reciprocal Rank Fusion: a chunk ranked r in a
// list scores 1/(rrfK+r). 60 is the value of the original paper, robust
// across corpora.
const rrfK = 60

// Knowledge is the knowledge index, in its own SQLite database: chunks and
// keyword index in tables, vectors quantised to int8 in a sqlite-vec vec0
// table, searched by both and merged with Reciprocal Rank Fusion.
type Knowledge struct {
	db  *sql.DB
	now func() time.Time
}

var _ ports.KnowledgeIndex = (*Knowledge)(nil)

// OpenKnowledge opens (or creates) the knowledge index. now is the clock
// of IndexedAt; nil is time.Now.
func OpenKnowledge(ctx context.Context, path string, now func() time.Time) (*Knowledge, error) {
	if now == nil {
		now = time.Now
	}
	db, err := open(ctx, path, knowledgeMigrations)
	if err != nil {
		return nil, err
	}
	return &Knowledge{db: db, now: now}, nil
}

// Close closes the index.
func (k *Knowledge) Close() error {
	if err := k.db.Close(); err != nil {
		return fmt.Errorf("sqlite: closing the knowledge index: %w", err)
	}
	return nil
}

// Model returns the model of the index, zero before the first SetModel.
func (k *Knowledge) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	return readModel(ctx, k.db)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readModel(ctx context.Context, q queryer) (ports.EmbeddingModel, error) {
	var id, dims string
	err := q.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT value FROM knowledge_meta WHERE key = 'model'), ''),
		COALESCE((SELECT value FROM knowledge_meta WHERE key = 'dimensions'), '0')`).Scan(&id, &dims)
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	n, err := strconv.Atoi(dims)
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("sqlite: knowledge dimensions %q: %w", dims, err)
	}
	return ports.EmbeddingModel{ID: id, Dimensions: n}, nil
}

// SetModel declares the model of the vectors to come. A new model empties
// the index and creates the vector table at the model's size.
func (k *Knowledge) SetModel(ctx context.Context, m ports.EmbeddingModel) (bool, error) {
	if m.ID == "" || m.Dimensions <= 0 {
		return false, fmt.Errorf("sqlite: knowledge model %+v: %w", m, ports.ErrKnowledgeModelMismatch)
	}
	tx, err := k.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	current, err := readModel(ctx, tx)
	if err != nil {
		return false, err
	}
	if current == m {
		return false, nil
	}
	stmts := []string{
		`DELETE FROM knowledge_chunks`,
		`DELETE FROM knowledge_sources`,
		`DROP TABLE IF EXISTS chunks_vec`,
		// L2 distance on unit vectors ranks like the cosine.
		fmt.Sprintf(`CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding int8[%d])`, m.Dimensions),
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return false, fmt.Errorf("sqlite: knowledge model change: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge_meta (key, value) VALUES ('model', ?1), ('dimensions', ?2)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, m.ID, strconv.Itoa(m.Dimensions)); err != nil {
		return false, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	return true, nil
}

// Upsert replaces every chunk of a source, in one transaction.
func (k *Knowledge) Upsert(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if !ports.KnownKnowledgeKind(src.Kind) {
		return fmt.Errorf("sqlite: knowledge source of kind %q: %w", src.Kind, ports.ErrKnowledgeUnknownKind)
	}
	tx, err := k.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	m, err := readModel(ctx, tx)
	if err != nil {
		return err
	}
	if m.Dimensions == 0 {
		return fmt.Errorf("sqlite: no model set: %w", ports.ErrKnowledgeModelMismatch)
	}
	for i, c := range chunks {
		if len(c.Vector) != m.Dimensions {
			return fmt.Errorf("sqlite: chunk %d has %d values, the model %s has %d: %w",
				i, len(c.Vector), m.ID, m.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	if err := forget(ctx, tx, src.KnowledgeRef); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO knowledge_sources (kind, ref, fingerprint, indexed_at) VALUES (?, ?, ?, ?)`,
		src.Kind, src.Ref, src.Fingerprint, nanos(k.now()))
	if err != nil {
		return fmt.Errorf("sqlite: knowledge source: %w", err)
	}
	sourceID, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("sqlite: knowledge source: %w", err)
	}
	for i, c := range chunks {
		res, err := tx.ExecContext(ctx, `INSERT INTO knowledge_chunks (source_id, ord, text, model, dimensions, account, folders, sender, sender_domain, at, page, chapter, project)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sourceID, i, c.Text, m.ID, m.Dimensions, c.Meta.Account, jsonSet(c.Meta.Folders), c.Meta.Sender, c.Meta.SenderDomain,
			unixOrNull(c.Meta.Date), c.Meta.Page, c.Meta.Chapter, c.Meta.Project)
		if err != nil {
			return fmt.Errorf("sqlite: knowledge chunk: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("sqlite: knowledge chunk: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunks_vec (rowid, embedding) VALUES (?, vec_quantize_int8(vec_f32(?), 'unit'))`,
			id, float32Blob(c.Vector)); err != nil {
			return fmt.Errorf("sqlite: knowledge vector: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: knowledge upsert: %w", err)
	}
	return nil
}

// Forget removes a source with its chunks and vectors.
func (k *Knowledge) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	tx, err := k.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := forget(ctx, tx, ref); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: knowledge forget: %w", err)
	}
	return nil
}

func forget(ctx context.Context, tx *sql.Tx, ref ports.KnowledgeRef) error {
	var vectors bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name = 'chunks_vec')`).Scan(&vectors); err != nil {
		return fmt.Errorf("sqlite: knowledge forget: %w", err)
	}
	const chunksOf = `SELECT c.id FROM knowledge_chunks c JOIN knowledge_sources s ON s.id = c.source_id WHERE s.kind = ?1 AND s.ref = ?2`
	stmts := []string{
		`DELETE FROM knowledge_chunks WHERE id IN (` + chunksOf + `)`,
		`DELETE FROM knowledge_sources WHERE kind = ?1 AND ref = ?2`,
	}
	if vectors {
		stmts = append([]string{`DELETE FROM chunks_vec WHERE rowid IN (` + chunksOf + `)`}, stmts...)
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s, ref.Kind, ref.Ref); err != nil {
			return fmt.Errorf("sqlite: knowledge forget: %w", err)
		}
	}
	return nil
}

// Sources lists the indexed sources, by kind then reference.
func (k *Knowledge) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	rows, err := k.db.QueryContext(ctx, `SELECT s.kind, s.ref, s.fingerprint, s.indexed_at, COUNT(c.id)
		FROM knowledge_sources s LEFT JOIN knowledge_chunks c ON c.source_id = s.id
		GROUP BY s.id ORDER BY s.kind, s.ref`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.KnowledgeSource
	for rows.Next() {
		var s ports.KnowledgeSource
		var at int64
		if err := rows.Scan(&s.Kind, &s.Ref, &s.Fingerprint, &at, &s.Chunks); err != nil {
			return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
		}
		s.IndexedAt = fromNanos(at)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
	}
	return out, nil
}

// Search merges the nearest vectors and the best keyword matches with
// Reciprocal Rank Fusion. Each list brings up to four times the limit
// candidates, at least 20, all of them inside the query's filter.
func (k *Knowledge) Search(ctx context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = ports.KnowledgeDefaultResults
	}
	limit = min(limit, ports.KnowledgeMaxResults)
	candidates := max(4*limit, 20)
	where, args := filterSQL(q.Filter)

	scores := map[int64]float64{}
	if len(q.Vector) > 0 {
		ids, err := k.nearest(ctx, q.Vector, candidates, where, args)
		if err != nil {
			return nil, err
		}
		fuse(scores, ids)
	}
	if expr := anyWord(q.Text); expr != "" {
		ids, err := k.keywords(ctx, expr, candidates, where, args)
		if err != nil {
			return nil, err
		}
		fuse(scores, ids)
	}
	if len(scores) == 0 {
		return nil, nil
	}
	ranked := make([]int64, 0, len(scores))
	for id := range scores {
		ranked = append(ranked, id)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if scores[ranked[i]] != scores[ranked[j]] {
			return scores[ranked[i]] > scores[ranked[j]]
		}
		return ranked[i] < ranked[j]
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	hits := make([]ports.KnowledgeHit, 0, len(ranked))
	for _, id := range ranked {
		h := ports.KnowledgeHit{Score: scores[id]}
		var at sql.NullInt64
		var folders string
		err := k.db.QueryRowContext(ctx, `SELECT s.kind, s.ref, c.ord, c.text, c.account, c.folders, c.sender, c.sender_domain, c.at, c.page, c.chapter, c.project
			FROM knowledge_chunks c JOIN knowledge_sources s ON s.id = c.source_id WHERE c.id = ?`, id).
			Scan(&h.Kind, &h.Ref, &h.Chunk, &h.Text, &h.Meta.Account, &folders, &h.Meta.Sender, &h.Meta.SenderDomain, &at, &h.Meta.Page, &h.Meta.Chapter, &h.Meta.Project)
		if errors.Is(err, sql.ErrNoRows) {
			continue // forgotten between the two reads
		}
		if err != nil {
			return nil, fmt.Errorf("sqlite: knowledge hit: %w", err)
		}
		if at.Valid {
			h.Meta.Date = time.Unix(at.Int64, 0).UTC()
		}
		if err := json.Unmarshal([]byte(folders), &h.Meta.Folders); err != nil {
			return nil, fmt.Errorf("sqlite: knowledge hit folders: %w", err)
		}
		hits = append(hits, h)
	}
	return hits, nil
}

func (k *Knowledge) nearest(ctx context.Context, v []float32, n int, where string, args []any) ([]int64, error) {
	m, err := readModel(ctx, k.db)
	if err != nil {
		return nil, err
	}
	if m.Dimensions == 0 {
		return nil, nil // nothing indexed yet
	}
	if len(v) != m.Dimensions {
		return nil, fmt.Errorf("sqlite: query of %d values, the model %s has %d: %w",
			len(v), m.ID, m.Dimensions, ports.ErrKnowledgeModelMismatch)
	}
	if where == "" {
		return queryIDs(ctx, k.db, `SELECT rowid FROM chunks_vec
		WHERE embedding MATCH vec_quantize_int8(vec_f32(?), 'unit') AND k = ? ORDER BY distance`, float32Blob(v), n)
	}
	// A filtered search scans the chunks that match, exhaustively as the
	// vec0 search does: the k nearest are then all inside the filter.
	return queryIDs(ctx, k.db, `SELECT c.id FROM knowledge_chunks c
		JOIN knowledge_sources s ON s.id = c.source_id JOIN chunks_vec v ON v.rowid = c.id
		WHERE `+where+` ORDER BY vec_distance_l2(v.embedding, vec_quantize_int8(vec_f32(?), 'unit')), c.id LIMIT ?`,
		append(append([]any{}, args...), float32Blob(v), n)...)
}

func (k *Knowledge) keywords(ctx context.Context, expr string, n int, where string, args []any) ([]int64, error) {
	if where == "" {
		return queryIDs(ctx, k.db, `SELECT rowid FROM knowledge_fts WHERE knowledge_fts MATCH ? ORDER BY bm25(knowledge_fts) LIMIT ?`, expr, n)
	}
	return queryIDs(ctx, k.db, `SELECT f.rowid FROM knowledge_fts f
		JOIN knowledge_chunks c ON c.id = f.rowid JOIN knowledge_sources s ON s.id = c.source_id
		WHERE knowledge_fts MATCH ? AND `+where+` ORDER BY bm25(knowledge_fts) LIMIT ?`,
		append(append([]any{expr}, args...), n)...)
}

// filterSQL turns a filter into a condition on the chunk c and its source
// s, and its arguments; "" for no filter. Every value is an argument, the
// sets JSON arrays read by json_each: nothing of the filter becomes SQL.
func filterSQL(f *ports.KnowledgeFilter) (string, []any) {
	if f == nil {
		return "", nil
	}
	var args []any
	set := func(values []string) string {
		raw, _ := json.Marshal(values) // strings always marshal
		args = append(args, string(raw))
		return `(SELECT value FROM json_each(?))`
	}
	clauses := make([]string, 0, len(f.Clauses))
	for _, c := range f.Clauses {
		args = append(args, c.Kind)
		conds := []string{`s.kind = ?`}
		if len(c.Refs) > 0 {
			conds = append(conds, `s.ref IN `+set(c.Refs))
		}
		if len(c.ExceptRefs) > 0 {
			conds = append(conds, `s.ref NOT IN `+set(c.ExceptRefs))
		}
		for _, m := range c.Meta {
			column, ok := metaColumns[m.Field]
			var cond string
			switch {
			case !ok:
				conds = append(conds, `0`) // an unknown field is never met
				continue
			case m.Field == ports.KnowledgeFieldFolder:
				// Multi-valued: one of the chunk's folders is among the values.
				cond = `EXISTS (SELECT 1 FROM json_each(` + column + `) WHERE value IN ` + set(m.Values) + `)`
			default:
				cond = column + ` IN ` + set(m.Values)
			}
			if m.Not {
				cond = `NOT ` + cond
			}
			conds = append(conds, cond)
		}
		if !c.Since.IsZero() {
			conds = append(conds, `c.at >= ?`)
			args = append(args, ceilUnix(c.Since))
		}
		clauses = append(clauses, `(`+strings.Join(conds, ` AND `)+`)`)
	}
	where := `0`
	if len(clauses) > 0 {
		where = `(` + strings.Join(clauses, ` OR `) + `)`
	}
	if !f.From.IsZero() {
		where += ` AND c.at >= ?`
		args = append(args, ceilUnix(f.From))
	}
	if !f.To.IsZero() {
		where += ` AND c.at <= ?`
		args = append(args, f.To.Unix())
	}
	return where, args
}

// metaColumns are the columns of the metadata fields a filter reads.
var metaColumns = map[string]string{
	ports.KnowledgeFieldAccount:      "c.account",
	ports.KnowledgeFieldFolder:       "c.folders",
	ports.KnowledgeFieldSender:       "c.sender",
	ports.KnowledgeFieldSenderDomain: "c.sender_domain",
	ports.KnowledgeFieldProject:      "c.project",
}

// jsonSet is a set of values as a JSON array, never null.
func jsonSet(values []string) string {
	if values == nil {
		values = []string{}
	}
	raw, _ := json.Marshal(values) // strings always marshal
	return string(raw)
}

// ceilUnix is the first whole second at or after t: the dates of the
// chunks are whole seconds.
func ceilUnix(t time.Time) int64 {
	if t.Nanosecond() > 0 {
		return t.Unix() + 1
	}
	return t.Unix()
}

// unixOrNull is a date in Unix seconds, NULL when unknown.
func unixOrNull(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

func queryIDs(ctx context.Context, db *sql.DB, query string, args ...any) ([]int64, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: knowledge search: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("sqlite: knowledge search: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: knowledge search: %w", err)
	}
	return out, nil
}

// fuse adds the Reciprocal Rank Fusion score of a ranked list.
func fuse(scores map[int64]float64, ranked []int64) {
	for r, id := range ranked {
		scores[id] += 1 / float64(rrfK+r+1)
	}
}

// anyWord turns the user's text into a safe FTS5 expression matching any of
// its words, each one quoted: the FTS5 syntax of the input (operators,
// quotes, columns) is never interpreted.
func anyWord(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range words {
		words[i] = `"` + w + `"`
	}
	return strings.Join(words, " OR ")
}

// float32Blob encodes a vector as sqlite-vec reads it: little-endian
// float32 values.
func float32Blob(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}
