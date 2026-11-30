package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ScratchpadStore = (*Store)(nil)

// Scratchpad implements ports.ScratchpadStore: an empty scratchpad if the
// conversation has none.
func (store *Store) Scratchpad(ctx context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	var (
		scratchpad ports.Scratchpad
		timestamp  int64
	)
	err := store.database.QueryRowContext(ctx,
		`SELECT content, updated_at FROM scratchpads WHERE conversation_id = ?`, string(id)).Scan(&scratchpad.Content, &timestamp)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Scratchpad{}, nil
	}
	if err != nil {
		return ports.Scratchpad{}, fmt.Errorf("sqlite: scratchpad of %s: %w", id, err)
	}
	scratchpad.UpdatedAt = fromUnixNano(timestamp)
	return scratchpad, nil
}

// SetScratchpad implements ports.ScratchpadStore. An unknown conversation
// fails the foreign key: ports.ErrConversationNotFound.
func (store *Store) SetScratchpad(ctx context.Context, id ports.ConversationID, content string, updatedAt time.Time) (ports.Scratchpad, error) {
	_, err := store.database.ExecContext(ctx, `
INSERT INTO scratchpads (conversation_id, content, updated_at) VALUES (?, ?, ?)
ON CONFLICT (conversation_id) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at`,
		string(id), content, unixNano(updatedAt))
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ports.Scratchpad{}, fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
		}
		return ports.Scratchpad{}, fmt.Errorf("sqlite: scratchpad of %s: %w", id, err)
	}
	return ports.Scratchpad{Content: content, UpdatedAt: fromUnixNano(unixNano(updatedAt))}, nil
}
