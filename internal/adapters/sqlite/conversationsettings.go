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
	Pattern     string          `json:"pattern"`
	Level       string          `json:"level"`
	Constraints *constraintsRow `json:"constraints,omitempty"`
}

// constraintsRow is the stored shape of a rule's constraints (ADR 0079).
type constraintsRow struct {
	Folders    []string `json:"folders,omitempty"`
	Accounts   []string `json:"accounts,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
	Outside    string   `json:"outside,omitempty"`
}

// grantRow is the stored shape of a dedicated grant (ADR 0079).
type grantRow struct {
	Tool        string          `json:"tool"`
	Constraints *constraintsRow `json:"constraints,omitempty"`
}

func (row grantRow) grant() ports.Grant {
	return ports.Grant{Tool: row.Tool, Constraints: permissionRow{Constraints: row.Constraints}.rule().Constraints}
}

func grantRowOf(grant ports.Grant) grantRow {
	return grantRow{Tool: grant.Tool, Constraints: rowOf(ports.PermissionRule{Constraints: grant.Constraints}).Constraints}
}

func (row permissionRow) rule() ports.PermissionRule {
	rule := ports.PermissionRule{Pattern: row.Pattern, Level: ports.PermissionLevel(row.Level)}
	if constraints := row.Constraints; constraints != nil {
		rule.Constraints = &ports.Constraints{Folders: constraints.Folders, Accounts: constraints.Accounts, Recipients: constraints.Recipients, Outside: ports.PermissionLevel(constraints.Outside)}
	}
	return rule
}

func rowOf(rule ports.PermissionRule) permissionRow {
	row := permissionRow{Pattern: rule.Pattern, Level: string(rule.Level)}
	if constraints := rule.Constraints; constraints != nil {
		row.Constraints = &constraintsRow{Folders: constraints.Folders, Accounts: constraints.Accounts, Recipients: constraints.Recipients, Outside: string(constraints.Outside)}
	}
	return row
}

// ConversationSettings implements ports.ConversationSettingsStore: found
// false if the conversation has no settings (created before E26, or
// unknown).
func (store *Store) ConversationSettings(ctx context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	var (
		permissions, granted, project string
		out                           ports.ConversationSettings
	)
	err := store.database.QueryRowContext(ctx,
		`SELECT permissions, contaminated_grants, instructions, scope, project FROM conversation_settings WHERE conversation_id = ?`,
		string(id)).Scan(&permissions, &granted, &out.Instructions, &out.Scope, &project)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ConversationSettings{}, false, nil
	}
	if err != nil {
		return ports.ConversationSettings{}, false, fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	var rows []permissionRow
	if err := json.Unmarshal([]byte(permissions), &rows); err != nil {
		return ports.ConversationSettings{}, false, fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	for _, rule := range rows {
		out.Permissions = append(out.Permissions, rule.rule())
	}
	var grants []grantRow
	if err := json.Unmarshal([]byte(granted), &grants); err != nil {
		return ports.ConversationSettings{}, false, fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	for _, grant := range grants {
		out.ContaminatedGrants = append(out.ContaminatedGrants, grant.grant())
	}
	out.Project = ports.ProjectID(project)
	return out, true, nil
}

// SetConversationSettings implements ports.ConversationSettingsStore. An
// unknown conversation fails the foreign key: ports.ErrConversationNotFound.
func (store *Store) SetConversationSettings(ctx context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	rows := make([]permissionRow, 0, len(set.Permissions))
	for _, rule := range set.Permissions {
		rows = append(rows, rowOf(rule))
	}
	permissions, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	grants := make([]grantRow, 0, len(set.ContaminatedGrants))
	for _, grant := range set.ContaminatedGrants {
		grants = append(grants, grantRowOf(grant))
	}
	granted, err := json.Marshal(grants)
	if err != nil {
		return fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	_, err = store.database.ExecContext(ctx, `
INSERT INTO conversation_settings (conversation_id, permissions, contaminated_grants, instructions, scope, project, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (conversation_id) DO UPDATE SET
	permissions = excluded.permissions, contaminated_grants = excluded.contaminated_grants,
	instructions = excluded.instructions, scope = excluded.scope, project = excluded.project,
	updated_at = excluded.updated_at`,
		string(id), string(permissions), string(granted), set.Instructions, set.Scope, string(set.Project), unixNano(time.Now()))
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
		}
		return fmt.Errorf("sqlite: settings of %s: %w", id, err)
	}
	return nil
}
