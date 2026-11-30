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
	database *sql.DB
	now      func() time.Time
}

var _ ports.KnowledgeIndex = (*Knowledge)(nil)

// OpenKnowledge opens (or creates) the knowledge index. now is the clock
// of IndexedAt; nil is time.Now.
func OpenKnowledge(ctx context.Context, path string, now func() time.Time) (*Knowledge, error) {
	if now == nil {
		now = time.Now
	}
	database, err := open(ctx, path, knowledgeMigrations)
	if err != nil {
		return nil, err
	}
	return &Knowledge{database: database, now: now}, nil
}

// Close closes the index.
func (knowledge *Knowledge) Close() error {
	if err := knowledge.database.Close(); err != nil {
		return fmt.Errorf("sqlite: closing the knowledge index: %w", err)
	}
	return nil
}

// Model returns the model of the index, zero before the first SetModel.
func (knowledge *Knowledge) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	return readModel(ctx, knowledge.database)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, arguments ...any) *sql.Row
}

func readModel(ctx context.Context, querier queryer) (ports.EmbeddingModel, error) {
	var id, rawDimensions string
	err := querier.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT value FROM knowledge_meta WHERE key = 'model'), ''),
		COALESCE((SELECT value FROM knowledge_meta WHERE key = 'dimensions'), '0')`).Scan(&id, &rawDimensions)
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	dimensions, err := strconv.Atoi(rawDimensions)
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("sqlite: knowledge dimensions %q: %w", rawDimensions, err)
	}
	return ports.EmbeddingModel{ID: id, Dimensions: dimensions}, nil
}

// SetModel declares the model of the vectors to come. A new model empties
// the index and creates the vector table at the model's size.
func (knowledge *Knowledge) SetModel(ctx context.Context, model ports.EmbeddingModel) (bool, error) {
	if model.ID == "" || model.Dimensions <= 0 {
		return false, fmt.Errorf("sqlite: knowledge model %+v: %w", model, ports.ErrKnowledgeModelMismatch)
	}
	transaction, err := knowledge.database.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	current, err := readModel(ctx, transaction)
	if err != nil {
		return false, err
	}
	if current == model {
		return false, nil
	}
	statements := []string{
		`DELETE FROM knowledge_chunks`,
		`DELETE FROM knowledge_sources`,
		`DROP TABLE IF EXISTS chunks_vec`,
		// L2 distance on unit vectors ranks like the cosine.
		fmt.Sprintf(`CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding int8[%d])`, model.Dimensions),
	}
	for _, statement := range statements {
		if _, err := transaction.ExecContext(ctx, statement); err != nil {
			return false, fmt.Errorf("sqlite: knowledge model change: %w", err)
		}
	}
	if _, err := transaction.ExecContext(ctx, `INSERT INTO knowledge_meta (key, value) VALUES ('model', ?1), ('dimensions', ?2)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, model.ID, strconv.Itoa(model.Dimensions)); err != nil {
		return false, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return false, fmt.Errorf("sqlite: knowledge model: %w", err)
	}
	return true, nil
}

// Upsert replaces every chunk of a source, in one transaction.
func (knowledge *Knowledge) Upsert(ctx context.Context, source ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if !ports.KnownKnowledgeKind(source.Kind) {
		return fmt.Errorf("sqlite: knowledge source of kind %q: %w", source.Kind, ports.ErrKnowledgeUnknownKind)
	}
	transaction, err := knowledge.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	model, err := readModel(ctx, transaction)
	if err != nil {
		return err
	}
	if model.Dimensions == 0 {
		return fmt.Errorf("sqlite: no model set: %w", ports.ErrKnowledgeModelMismatch)
	}
	for i, chunk := range chunks {
		if len(chunk.Vector) != model.Dimensions {
			return fmt.Errorf("sqlite: chunk %d has %d values, the model %s has %d: %w",
				i, len(chunk.Vector), model.ID, model.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	if err := forget(ctx, transaction, source.KnowledgeRef); err != nil {
		return err
	}
	result, err := transaction.ExecContext(ctx, `INSERT INTO knowledge_sources (kind, ref, fingerprint, indexed_at) VALUES (?, ?, ?, ?)`,
		source.Kind, source.Ref, source.Fingerprint, unixNano(knowledge.now()))
	if err != nil {
		return fmt.Errorf("sqlite: knowledge source: %w", err)
	}
	sourceID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("sqlite: knowledge source: %w", err)
	}
	for i, chunk := range chunks {
		result, err := transaction.ExecContext(ctx, `INSERT INTO knowledge_chunks (source_id, ord, text, model, dimensions, account, folders, sender, sender_domain, at, page, chapter, project)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sourceID, i, chunk.Text, model.ID, model.Dimensions, chunk.Meta.Account, jsonSet(chunk.Meta.Folders), chunk.Meta.Sender, chunk.Meta.SenderDomain,
			unixOrNull(chunk.Meta.Date), chunk.Meta.Page, chunk.Meta.Chapter, chunk.Meta.Project)
		if err != nil {
			return fmt.Errorf("sqlite: knowledge chunk: %w", err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return fmt.Errorf("sqlite: knowledge chunk: %w", err)
		}
		if _, err := transaction.ExecContext(ctx, `INSERT INTO chunks_vec (rowid, embedding) VALUES (?, vec_quantize_int8(vec_f32(?), 'unit'))`,
			id, float32Blob(chunk.Vector)); err != nil {
			return fmt.Errorf("sqlite: knowledge vector: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("sqlite: knowledge upsert: %w", err)
	}
	return nil
}

// Forget removes a source with its chunks and vectors.
func (knowledge *Knowledge) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	transaction, err := knowledge.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: knowledge transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	if err := forget(ctx, transaction, ref); err != nil {
		return err
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("sqlite: knowledge forget: %w", err)
	}
	return nil
}

func forget(ctx context.Context, transaction *sql.Tx, ref ports.KnowledgeRef) error {
	var vectors bool
	if err := transaction.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name = 'chunks_vec')`).Scan(&vectors); err != nil {
		return fmt.Errorf("sqlite: knowledge forget: %w", err)
	}
	const chunksOf = `SELECT c.id FROM knowledge_chunks c JOIN knowledge_sources s ON s.id = c.source_id WHERE s.kind = ?1 AND s.ref = ?2`
	statements := []string{
		`DELETE FROM knowledge_chunks WHERE id IN (` + chunksOf + `)`,
		`DELETE FROM knowledge_sources WHERE kind = ?1 AND ref = ?2`,
	}
	if vectors {
		statements = append([]string{`DELETE FROM chunks_vec WHERE rowid IN (` + chunksOf + `)`}, statements...)
	}
	for _, statement := range statements {
		if _, err := transaction.ExecContext(ctx, statement, ref.Kind, ref.Ref); err != nil {
			return fmt.Errorf("sqlite: knowledge forget: %w", err)
		}
	}
	return nil
}

// Sources lists the indexed sources, by kind then reference.
func (knowledge *Knowledge) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	rows, err := knowledge.database.QueryContext(ctx, `SELECT s.kind, s.ref, s.fingerprint, s.indexed_at, COUNT(c.id)
		FROM knowledge_sources s LEFT JOIN knowledge_chunks c ON c.source_id = s.id
		GROUP BY s.id ORDER BY s.kind, s.ref`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.KnowledgeSource
	for rows.Next() {
		var source ports.KnowledgeSource
		var timestamp int64
		if err := rows.Scan(&source.Kind, &source.Ref, &source.Fingerprint, &timestamp, &source.Chunks); err != nil {
			return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
		}
		source.IndexedAt = fromUnixNano(timestamp)
		out = append(out, source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: knowledge sources: %w", err)
	}
	return out, nil
}

// Search merges the nearest vectors and the best keyword matches with
// Reciprocal Rank Fusion. Each list brings up to four times the limit
// candidates, at least 20, all of them inside the query's filter.
func (knowledge *Knowledge) Search(ctx context.Context, query ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = ports.KnowledgeDefaultResults
	}
	limit = min(limit, ports.KnowledgeMaxResults)
	candidates := max(4*limit, 20)
	where, arguments := filterSQL(query.Filter)

	scores := map[int64]float64{}
	if len(query.Vector) > 0 {
		ids, err := knowledge.nearest(ctx, query.Vector, candidates, where, arguments)
		if err != nil {
			return nil, err
		}
		fuse(scores, ids)
	}
	if expression := anyWord(query.Text); expression != "" {
		ids, err := knowledge.keywords(ctx, expression, candidates, where, arguments)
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
	sort.Slice(ranked, func(left, right int) bool {
		if scores[ranked[left]] != scores[ranked[right]] {
			return scores[ranked[left]] > scores[ranked[right]]
		}
		return ranked[left] < ranked[right]
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	hits := make([]ports.KnowledgeHit, 0, len(ranked))
	for _, id := range ranked {
		hit := ports.KnowledgeHit{Score: scores[id]}
		var timestamp sql.NullInt64
		var folders string
		err := knowledge.database.QueryRowContext(ctx, `SELECT s.kind, s.ref, c.ord, c.text, c.account, c.folders, c.sender, c.sender_domain, c.at, c.page, c.chapter, c.project
			FROM knowledge_chunks c JOIN knowledge_sources s ON s.id = c.source_id WHERE c.id = ?`, id).
			Scan(&hit.Kind, &hit.Ref, &hit.Chunk, &hit.Text, &hit.Meta.Account, &folders, &hit.Meta.Sender, &hit.Meta.SenderDomain, &timestamp, &hit.Meta.Page, &hit.Meta.Chapter, &hit.Meta.Project)
		if errors.Is(err, sql.ErrNoRows) {
			continue // forgotten between the two reads
		}
		if err != nil {
			return nil, fmt.Errorf("sqlite: knowledge hit: %w", err)
		}
		if timestamp.Valid {
			hit.Meta.Date = time.Unix(timestamp.Int64, 0).UTC()
		}
		if err := json.Unmarshal([]byte(folders), &hit.Meta.Folders); err != nil {
			return nil, fmt.Errorf("sqlite: knowledge hit folders: %w", err)
		}
		hits = append(hits, hit)
	}
	return hits, nil
}

func (knowledge *Knowledge) nearest(ctx context.Context, vector []float32, limit int, where string, arguments []any) ([]int64, error) {
	model, err := readModel(ctx, knowledge.database)
	if err != nil {
		return nil, err
	}
	if model.Dimensions == 0 {
		return nil, nil // nothing indexed yet
	}
	if len(vector) != model.Dimensions {
		return nil, fmt.Errorf("sqlite: query of %d values, the model %s has %d: %w",
			len(vector), model.ID, model.Dimensions, ports.ErrKnowledgeModelMismatch)
	}
	if where == "" {
		return queryIDs(ctx, knowledge.database, `SELECT rowid FROM chunks_vec
		WHERE embedding MATCH vec_quantize_int8(vec_f32(?), 'unit') AND k = ? ORDER BY distance`, float32Blob(vector), limit)
	}
	// A filtered search scans the chunks that match, exhaustively as the
	// vec0 search does: the k nearest are then all inside the filter.
	return queryIDs(ctx, knowledge.database, `SELECT c.id FROM knowledge_chunks c
		JOIN knowledge_sources s ON s.id = c.source_id JOIN chunks_vec v ON v.rowid = c.id
		WHERE `+where+` ORDER BY vec_distance_l2(v.embedding, vec_quantize_int8(vec_f32(?), 'unit')), c.id LIMIT ?`,
		append(append([]any{}, arguments...), float32Blob(vector), limit)...)
}

func (knowledge *Knowledge) keywords(ctx context.Context, expression string, limit int, where string, arguments []any) ([]int64, error) {
	if where == "" {
		return queryIDs(ctx, knowledge.database, `SELECT rowid FROM knowledge_fts WHERE knowledge_fts MATCH ? ORDER BY bm25(knowledge_fts) LIMIT ?`, expression, limit)
	}
	return queryIDs(ctx, knowledge.database, `SELECT f.rowid FROM knowledge_fts f
		JOIN knowledge_chunks c ON c.id = f.rowid JOIN knowledge_sources s ON s.id = c.source_id
		WHERE knowledge_fts MATCH ? AND `+where+` ORDER BY bm25(knowledge_fts) LIMIT ?`,
		append(append([]any{expression}, arguments...), limit)...)
}

// filterSQL turns a filter into a condition on the chunk c and its source
// s, and its arguments; "" for no filter. Every value is an argument, the
// sets JSON arrays read by json_each: nothing of the filter becomes SQL.
func filterSQL(filter *ports.KnowledgeFilter) (string, []any) {
	if filter == nil {
		return "", nil
	}
	var arguments []any
	set := func(values []string) string {
		raw, _ := json.Marshal(values) // strings always marshal
		arguments = append(arguments, string(raw))
		return `(SELECT value FROM json_each(?))`
	}
	clauses := make([]string, 0, len(filter.Clauses))
	for _, clause := range filter.Clauses {
		arguments = append(arguments, clause.Kind)
		conds := []string{`s.kind = ?`}
		if len(clause.Refs) > 0 {
			conds = append(conds, `s.ref IN `+set(clause.Refs))
		}
		if len(clause.ExceptRefs) > 0 {
			conds = append(conds, `s.ref NOT IN `+set(clause.ExceptRefs))
		}
		for _, match := range clause.Meta {
			column, ok := metaColumns[match.Field]
			var cond string
			switch {
			case !ok:
				conds = append(conds, `0`) // an unknown field is never met
				continue
			case match.Field == ports.KnowledgeFieldFolder:
				// Multi-valued: one of the chunk's folders is among the values.
				cond = `EXISTS (SELECT 1 FROM json_each(` + column + `) WHERE value IN ` + set(match.Values) + `)`
			default:
				cond = column + ` IN ` + set(match.Values)
			}
			if match.Not {
				cond = `NOT ` + cond
			}
			conds = append(conds, cond)
		}
		if !clause.Since.IsZero() {
			conds = append(conds, `c.at >= ?`)
			arguments = append(arguments, ceilUnix(clause.Since))
		}
		clauses = append(clauses, `(`+strings.Join(conds, ` AND `)+`)`)
	}
	where := `0`
	if len(clauses) > 0 {
		where = `(` + strings.Join(clauses, ` OR `) + `)`
	}
	if !filter.From.IsZero() {
		where += ` AND c.at >= ?`
		arguments = append(arguments, ceilUnix(filter.From))
	}
	if !filter.To.IsZero() {
		where += ` AND c.at <= ?`
		arguments = append(arguments, filter.To.Unix())
	}
	return where, arguments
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
func ceilUnix(moment time.Time) int64 {
	if moment.Nanosecond() > 0 {
		return moment.Unix() + 1
	}
	return moment.Unix()
}

// unixOrNull is a date in Unix seconds, NULL when unknown.
func unixOrNull(moment time.Time) any {
	if moment.IsZero() {
		return nil
	}
	return moment.Unix()
}

func queryIDs(ctx context.Context, database *sql.DB, query string, arguments ...any) ([]int64, error) {
	rows, err := database.QueryContext(ctx, query, arguments...)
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
	for rank, id := range ranked {
		scores[id] += 1 / float64(rrfK+rank+1)
	}
}

// anyWord turns the user's text into a safe FTS5 expression matching any of
// its words, each one quoted: the FTS5 syntax of the input (operators,
// quotes, columns) is never interpreted.
func anyWord(text string) string {
	words := strings.FieldsFunc(text, func(character rune) bool { return !unicode.IsLetter(character) && !unicode.IsDigit(character) })
	for i, word := range words {
		words[i] = `"` + word + `"`
	}
	return strings.Join(words, " OR ")
}

// float32Blob encodes a vector as sqlite-vec reads it: little-endian
// float32 values.
func float32Blob(vector []float32) []byte {
	blob := make([]byte, 4*len(vector))
	for i, value := range vector {
		binary.LittleEndian.PutUint32(blob[4*i:], math.Float32bits(value))
	}
	return blob
}
