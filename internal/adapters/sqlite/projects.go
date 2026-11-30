package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ProjectStore = (*Store)(nil)

// projectColumns are the columns of projects, in the order scanProject
// reads them.
const projectColumns = `id, name, archived, permissions, contaminated_grants, scope, folders,
	instructions, provider, model, created_at, updated_at`

// Projects implements ports.ProjectStore: every project, archived ones
// included, by name whatever its case.
func (store *Store) Projects(ctx context.Context) ([]ports.Project, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT `+projectColumns+` FROM projects ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: projects: %w", err)
	}
	return out, nil
}

// Project implements ports.ProjectStore.
func (store *Store) Project(ctx context.Context, id ports.ProjectID) (ports.Project, error) {
	return projectIn(ctx, store.database, id)
}

// CreateProject implements ports.ProjectStore.
func (store *Store) CreateProject(ctx context.Context, project ports.Project) error {
	if err := writeProject(ctx, store.database, `INSERT INTO projects (`+projectColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, project); err != nil {
		return fmt.Errorf("sqlite: project %s: %w", project.ID, err)
	}
	return nil
}

// UpdateProject implements ports.ProjectStore: the read, the change and
// the write in one transaction holding the write lock from the start,
// serialised with the other updates.
func (store *Store) UpdateProject(ctx context.Context, id ports.ProjectID, change func(*ports.Project) error) (ports.Project, error) {
	store.projectsMu.Lock()
	defer store.projectsMu.Unlock()
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	defer func() { _ = transaction.Rollback() }()
	// The write lock first: a deferred transaction reading first would hold
	// a snapshot another commit can make stale, and its write would then
	// fail with SQLITE_BUSY_SNAPSHOT, which the busy timeout never retries.
	// A write as the first statement waits for the lock instead.
	if _, err := transaction.ExecContext(ctx, `UPDATE projects SET updated_at = updated_at WHERE id = ?`, string(id)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	project, err := projectIn(ctx, transaction, id)
	if err != nil {
		return ports.Project{}, err
	}
	if err := change(&project); err != nil {
		return ports.Project{}, err
	}
	project.ID = id
	if err := writeProject(ctx, transaction, `UPDATE projects SET id = ?, name = ?, archived = ?, permissions = ?, contaminated_grants = ?,
	scope = ?, folders = ?, instructions = ?, provider = ?, model = ?, created_at = ?, updated_at = ? WHERE id = ?`, project, string(id)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if err := transaction.Commit(); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	return project, nil
}

// DeleteProject implements ports.ProjectStore: the emptiness is checked by
// the delete statement itself, so a conversation moved in meanwhile keeps
// the project.
func (store *Store) DeleteProject(ctx context.Context, id ports.ProjectID) error {
	result, err := store.database.ExecContext(ctx, `DELETE FROM projects WHERE id = ?1
	AND NOT EXISTS (SELECT 1 FROM conversation_settings WHERE project = ?1)`, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if affected, err := result.RowsAffected(); err != nil || affected > 0 {
		return err //nolint:wrapcheck // nil, or the driver's own count error
	}
	if _, err := store.Project(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("sqlite: project %s: %w", id, ports.ErrProjectNotEmpty)
}

// ConversationsOf implements ports.ProjectStore, from the index of
// conversation_settings.project.
func (store *Store) ConversationsOf(ctx context.Context, id ports.ProjectID) ([]ports.ConversationID, error) {
	ids, err := queryStrings(ctx, store.database, `SELECT s.conversation_id FROM conversation_settings s
	JOIN conversations c ON c.id = s.conversation_id
	WHERE s.project = ? ORDER BY c.pinned DESC, c.updated_at DESC`, string(id))
	if err != nil {
		return nil, fmt.Errorf("sqlite: conversations of %s: %w", id, err)
	}
	out := make([]ports.ConversationID, 0, len(ids))
	for _, conversationID := range ids {
		out = append(out, ports.ConversationID(conversationID))
	}
	return out, nil
}

// rowScanner is a *sql.Row or a *sql.Rows.
type rowScanner interface{ Scan(dest ...any) error }

// execQuerier is a *sql.DB or a *sql.Tx.
type execQuerier interface {
	ExecContext(ctx context.Context, query string, arguments ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, arguments ...any) *sql.Row
}

func projectIn(ctx context.Context, querier execQuerier, id ports.ProjectID) (ports.Project, error) {
	project, err := scanProject(querier.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE id = ?`, string(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, ports.ErrProjectNotFound)
	}
	return project, err
}

func scanProject(row rowScanner) (ports.Project, error) {
	var (
		project                         ports.Project
		id, permissions, granted, roots string
		created, updated                int64
	)
	if err := row.Scan(&id, &project.Name, &project.Archived, &permissions, &granted, &project.Scope, &roots,
		&project.Instructions, &project.Provider, &project.Model, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ports.Project{}, err //nolint:wrapcheck // read by projectIn
		}
		return ports.Project{}, fmt.Errorf("sqlite: project: %w", err)
	}
	project.ID, project.CreatedAt, project.UpdatedAt = ports.ProjectID(id), fromUnixNano(created), fromUnixNano(updated)
	var rules []permissionRow
	var grants []grantRow
	if err := errors.Join(json.Unmarshal([]byte(permissions), &rules), json.Unmarshal([]byte(granted), &grants),
		json.Unmarshal([]byte(roots), &project.Folders)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if len(project.Folders) == 0 {
		project.Folders = nil
	}
	for _, rule := range rules {
		project.Permissions = append(project.Permissions, rule.rule())
	}
	for _, grant := range grants {
		project.ContaminatedGrants = append(project.ContaminatedGrants, grant.grant())
	}
	return project, nil
}

// writeProject runs query with the project's columns, in the order of
// projectColumns, followed by extra.
func writeProject(ctx context.Context, querier execQuerier, query string, project ports.Project, extra ...any) error {
	rules := make([]permissionRow, 0, len(project.Permissions))
	for _, rule := range project.Permissions {
		rules = append(rules, rowOf(rule))
	}
	grants := make([]grantRow, 0, len(project.ContaminatedGrants))
	for _, grant := range project.ContaminatedGrants {
		grants = append(grants, grantRowOf(grant))
	}
	folders := project.Folders
	if folders == nil {
		folders = []string{}
	}
	permissions, permissionsErr := json.Marshal(rules)
	granted, grantsErr := json.Marshal(grants)
	roots, foldersErr := json.Marshal(folders)
	if err := errors.Join(permissionsErr, grantsErr, foldersErr); err != nil {
		return err //nolint:wrapcheck // wrapped by the callers
	}
	arguments := append([]any{string(project.ID), project.Name, project.Archived, string(permissions), string(granted), project.Scope, string(roots),
		project.Instructions, project.Provider, project.Model, unixNano(project.CreatedAt), unixNano(project.UpdatedAt)}, extra...)
	_, err := querier.ExecContext(ctx, query, arguments...)
	return err //nolint:wrapcheck // wrapped by the callers
}
