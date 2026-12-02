package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/easycraft/kleia/internal/ports"
)

// SaveMemory implements ports.MemoryStore. The id is the decimal rowid; an
// identical text keeps its first row, whose id is returned. The project
// column of migration 13 is left at its default until a later migration
// drops it.
func (store *Store) SaveMemory(ctx context.Context, memory ports.Memory) (ports.MemoryID, error) {
	// One statement: a concurrent delete cannot slip between the insert and
	// the read of the id. The no-op update keeps the first row (and its date).
	var id int64
	if err := store.database.QueryRowContext(ctx,
		`INSERT INTO memories (text, created_at) VALUES (?, ?)
ON CONFLICT (project, text) DO UPDATE SET text = excluded.text RETURNING id`,
		memory.Text, unixNano(memory.CreatedAt)).Scan(&id); err != nil {
		return "", fmt.Errorf("sqlite: save memory: %w", err)
	}
	return ports.MemoryID(strconv.FormatInt(id, 10)), nil
}

// SearchMemories implements ports.MemoryStore: every word of the query must
// be present, the last one may be the start of a word (as for the
// conversations); ranked by relevance (BM25). A query without any word, or
// a limit below 1, finds nothing.
func (store *Store) SearchMemories(ctx context.Context, query string, limit int) ([]ports.Memory, error) {
	match := matchExpression(query)
	if match == "" || limit < 1 {
		return nil, nil
	}
	rows, err := store.database.QueryContext(ctx, `
SELECT m.id, m.text, m.created_at
FROM memories_fts JOIN memories m ON m.id = memories_fts.rowid
WHERE memories_fts MATCH ?
ORDER BY bm25(memories_fts), m.created_at DESC, m.id DESC
LIMIT ?`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: search memories: %w", err)
	}
	return scanMemories(rows)
}

// ListMemories implements ports.MemoryStore: the most recent first.
func (store *Store) ListMemories(ctx context.Context) ([]ports.Memory, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT id, text, created_at FROM memories
ORDER BY created_at DESC, id DESC`)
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

func scanMemories(rows *sql.Rows) ([]ports.Memory, error) {
	defer func() { _ = rows.Close() }()
	var out []ports.Memory
	for rows.Next() {
		var (
			id      int64
			memory  ports.Memory
			created int64
		)
		if err := rows.Scan(&id, &memory.Text, &created); err != nil {
			return nil, fmt.Errorf("sqlite: memory: %w", err)
		}
		memory.ID, memory.CreatedAt = ports.MemoryID(strconv.FormatInt(id, 10)), fromUnixNano(created)
		out = append(out, memory)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: memories: %w", err)
	}
	return out, nil
}
