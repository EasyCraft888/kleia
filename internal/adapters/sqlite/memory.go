package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/easycraft/kleia/internal/ports"
)

// SaveMemory implements ports.MemoryStore. The id is the decimal rowid; an
// identical text in the same project keeps its first row, whose id is
// returned.
func (store *Store) SaveMemory(ctx context.Context, memory ports.Memory) (ports.MemoryID, error) {
	// One statement: a concurrent delete cannot slip between the insert and
	// the read of the id. The no-op update keeps the first row (and its date).
	var id int64
	if err := store.database.QueryRowContext(ctx,
		`INSERT INTO memories (text, created_at, project) VALUES (?, ?, ?)
ON CONFLICT (project, text) DO UPDATE SET text = excluded.text RETURNING id`,
		memory.Text, unixNano(memory.CreatedAt), string(memory.Project)).Scan(&id); err != nil {
		return "", fmt.Errorf("sqlite: save memory: %w", err)
	}
	return ports.MemoryID(strconv.FormatInt(id, 10)), nil
}

// projectArguments are the arguments of the condition of a filter on the
// project of m, "(? OR m.project = ?)": every memory, or those of one
// project.
func projectArguments(filter ports.ProjectFilter) []any {
	return []any{filter.All, string(filter.Project)}
}

// SearchMemories implements ports.MemoryStore: every word of the query must
// be present, the last one may be the start of a word (as for the
// conversations); ranked by relevance (BM25). A query without any word, or
// a limit below 1, finds nothing.
func (store *Store) SearchMemories(ctx context.Context, query string, limit int, filter ports.ProjectFilter) ([]ports.Memory, error) {
	match := matchExpression(query)
	if match == "" || limit < 1 {
		return nil, nil
	}
	rows, err := store.database.QueryContext(ctx, `
SELECT m.id, m.text, m.created_at, m.project
FROM memories_fts JOIN memories m ON m.id = memories_fts.rowid
WHERE memories_fts MATCH ? AND (? OR m.project = ?)
ORDER BY bm25(memories_fts), m.created_at DESC, m.id DESC
LIMIT ?`, append(append([]any{match}, projectArguments(filter)...), limit)...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: search memories: %w", err)
	}
	return scanMemories(rows)
}

// ListMemories implements ports.MemoryStore: the most recent first.
func (store *Store) ListMemories(ctx context.Context, filter ports.ProjectFilter) ([]ports.Memory, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT m.id, m.text, m.created_at, m.project FROM memories m WHERE (? OR m.project = ?)
ORDER BY m.created_at DESC, m.id DESC`, projectArguments(filter)...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list memories: %w", err)
	}
	return scanMemories(rows)
}

// DeleteMemory implements ports.MemoryStore.
func (store *Store) DeleteMemory(ctx context.Context, id ports.MemoryID) error {
	number, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil {
		return fmt.Errorf("sqlite: memory %q: %w", id, ports.ErrMemoryNotFound)
	}
	result, err := store.database.ExecContext(ctx, `DELETE FROM memories WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("sqlite: delete memory %s: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err != nil || deleted == 0 {
		return fmt.Errorf("sqlite: memory %s: %w", id, ports.ErrMemoryNotFound)
	}
	return nil
}

// MoveMemory implements ports.MemoryStore: in one transaction, the same
// text already in the project is deleted (its full-text row with it), then
// the memory is attached to the project.
func (store *Store) MoveMemory(ctx context.Context, id ports.MemoryID, project ports.ProjectID) error {
	number, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil {
		return fmt.Errorf("sqlite: memory %q: %w", id, ports.ErrMemoryNotFound)
	}
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: move memory %s: %w", id, err)
	}
	defer func() { _ = transaction.Rollback() }()
	var text string
	err = transaction.QueryRowContext(ctx, `SELECT text FROM memories WHERE id = ?`, number).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("sqlite: memory %s: %w", id, ports.ErrMemoryNotFound)
	}
	if err != nil {
		return fmt.Errorf("sqlite: move memory %s: %w", id, err)
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM memories WHERE project = ? AND text = ? AND id <> ?`, string(project), text, number); err != nil {
		return fmt.Errorf("sqlite: move memory %s: %w", id, err)
	}
	if _, err := transaction.ExecContext(ctx, `UPDATE memories SET project = ? WHERE id = ?`, string(project), number); err != nil {
		return fmt.Errorf("sqlite: move memory %s: %w", id, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("sqlite: move memory %s: %w", id, err)
	}
	return nil
}

func scanMemories(rows *sql.Rows) ([]ports.Memory, error) {
	defer func() { _ = rows.Close() }()
	var out []ports.Memory
	for rows.Next() {
		var (
			id      int64
			memory  ports.Memory
			created int64
			project string
		)
		if err := rows.Scan(&id, &memory.Text, &created, &project); err != nil {
			return nil, fmt.Errorf("sqlite: memory: %w", err)
		}
		memory.ID, memory.CreatedAt, memory.Project = ports.MemoryID(strconv.FormatInt(id, 10)), fromUnixNano(created), ports.ProjectID(project)
		out = append(out, memory)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: memories: %w", err)
	}
	return out, nil
}
