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
func (s *Store) Scratchpad(ctx context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	var (
		p  ports.Scratchpad
		at int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT content, updated_at FROM scratchpads WHERE conversation_id = ?`, string(id)).Scan(&p.Content, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Scratchpad{}, nil
	}
	if err != nil {
		return ports.Scratchpad{}, fmt.Errorf("sqlite: scratchpad of %s: %w", id, err)
	}
	p.UpdatedAt = fromNanos(at)
	return p, nil
}

// SetScratchpad implements ports.ScratchpadStore. An unknown conversation
// fails the foreign key: ports.ErrConversationNotFound.
func (s *Store) SetScratchpad(ctx context.Context, id ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO scratchpads (conversation_id, content, updated_at) VALUES (?, ?, ?)
ON CONFLICT (conversation_id) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at`,
		string(id), content, nanos(at))
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ports.Scratchpad{}, fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
		}
		return ports.Scratchpad{}, fmt.Errorf("sqlite: scratchpad of %s: %w", id, err)
	}
	return ports.Scratchpad{Content: content, UpdatedAt: fromNanos(nanos(at))}, nil
}
