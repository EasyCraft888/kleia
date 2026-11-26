package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ConversationSettingsStore = (*Store)(nil)

// permissionRow is the stored shape of a rule: explicit names, so that
// renaming a Go field never breaks a saved conversation.
type permissionRow struct {
	Pattern string `json:"pattern"`
	Level   string `json:"level"`
}

// ConversationSettings implements ports.ConversationSettingsStore: found
// false if the conversation has no settings (created before E26, or
// unknown).
func (s *Store) ConversationSettings(ctx context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	var (
		perms string
		out   ports.ConversationSettings
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT permissions, instructions, scope FROM conversation_settings WHERE conversation_id = ?`,
		string(id)).Scan(&perms, &out.Instructions, &out.Scope)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ConversationSettings{}, false, nil
	}
	if err != nil {
		return ports.ConversationSettings{}, false, fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	var rows []permissionRow
	if err := json.Unmarshal([]byte(perms), &rows); err != nil {
		return ports.ConversationSettings{}, false, fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	for _, r := range rows {
		out.Permissions = append(out.Permissions, ports.PermissionRule{Pattern: r.Pattern, Level: ports.PermissionLevel(r.Level)})
	}
	return out, true, nil
}

// SetConversationSettings implements ports.ConversationSettingsStore. An
// unknown conversation fails the foreign key: ports.ErrConversationNotFound.
func (s *Store) SetConversationSettings(ctx context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	rows := make([]permissionRow, 0, len(set.Permissions))
	for _, r := range set.Permissions {
		rows = append(rows, permissionRow{Pattern: r.Pattern, Level: string(r.Level)})
	}
	perms, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO conversation_settings (conversation_id, permissions, instructions, scope, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (conversation_id) DO UPDATE SET
	permissions = excluded.permissions, instructions = excluded.instructions, scope = excluded.scope,
	updated_at = excluded.updated_at`,
		string(id), string(perms), set.Instructions, set.Scope, nanos(time.Now()))
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
		}
		return fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	return nil
}
