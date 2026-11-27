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
func (s *Store) Projects(ctx context.Context) ([]ports.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectColumns+` FROM projects ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: projects: %w", err)
	}
	return out, nil
}

// Project implements ports.ProjectStore.
func (s *Store) Project(ctx context.Context, id ports.ProjectID) (ports.Project, error) {
	return projectIn(ctx, s.db, id)
}

// CreateProject implements ports.ProjectStore.
func (s *Store) CreateProject(ctx context.Context, p ports.Project) error {
	if err := writeProject(ctx, s.db, `INSERT INTO projects (`+projectColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p); err != nil {
		return fmt.Errorf("sqlite: project %s: %w", p.ID, err)
	}
	return nil
}

// UpdateProject implements ports.ProjectStore: the read, the change and
// the write in one transaction holding the write lock from the start,
// serialised with the other updates.
func (s *Store) UpdateProject(ctx context.Context, id ports.ProjectID, change func(*ports.Project) error) (ports.Project, error) {
	s.projectsMu.Lock()
	defer s.projectsMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The write lock first: a deferred transaction reading first would hold
	// a snapshot another commit can make stale, and its write would then
	// fail with SQLITE_BUSY_SNAPSHOT, which the busy timeout never retries.
	// A write as the first statement waits for the lock instead.
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = updated_at WHERE id = ?`, string(id)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	p, err := projectIn(ctx, tx, id)
	if err != nil {
		return ports.Project{}, err
	}
	if err := change(&p); err != nil {
		return ports.Project{}, err
	}
	p.ID = id
	if err := writeProject(ctx, tx, `UPDATE projects SET id = ?, name = ?, archived = ?, permissions = ?, contaminated_grants = ?,
	scope = ?, folders = ?, instructions = ?, provider = ?, model = ?, created_at = ?, updated_at = ? WHERE id = ?`, p, string(id)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	return p, nil
}

// DeleteProject implements ports.ProjectStore: the emptiness is checked by
// the delete statement itself, so a conversation moved in meanwhile keeps
// the project.
func (s *Store) DeleteProject(ctx context.Context, id ports.ProjectID) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?1
	AND NOT EXISTS (SELECT 1 FROM conversation_settings WHERE project = ?1)`, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err //nolint:wrapcheck // nil, or the driver's own count error
	}
	if _, err := s.Project(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("sqlite: project %s: %w", id, ports.ErrProjectNotEmpty)
}

// ConversationsOf implements ports.ProjectStore, from the index of
// conversation_settings.project.
func (s *Store) ConversationsOf(ctx context.Context, id ports.ProjectID) ([]ports.ConversationID, error) {
	ids, err := queryStrings(ctx, s.db, `SELECT s.conversation_id FROM conversation_settings s
	JOIN conversations c ON c.id = s.conversation_id
	WHERE s.project = ? ORDER BY c.pinned DESC, c.updated_at DESC`, string(id))
	if err != nil {
		return nil, fmt.Errorf("sqlite: conversations of %s: %w", id, err)
	}
	out := make([]ports.ConversationID, 0, len(ids))
	for _, c := range ids {
		out = append(out, ports.ConversationID(c))
	}
	return out, nil
}

// rowScanner is a *sql.Row or a *sql.Rows.
type rowScanner interface{ Scan(dest ...any) error }

// execQuerier is a *sql.DB or a *sql.Tx.
type execQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func projectIn(ctx context.Context, q execQuerier, id ports.ProjectID) (ports.Project, error) {
	p, err := scanProject(q.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE id = ?`, string(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, ports.ErrProjectNotFound)
	}
	return p, err
}

func scanProject(row rowScanner) (ports.Project, error) {
	var (
		p                         ports.Project
		id, perms, granted, roots string
		created, updated          int64
	)
	if err := row.Scan(&id, &p.Name, &p.Archived, &perms, &granted, &p.Scope, &roots,
		&p.Instructions, &p.Provider, &p.Model, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ports.Project{}, err //nolint:wrapcheck // read by projectIn
		}
		return ports.Project{}, fmt.Errorf("sqlite: project: %w", err)
	}
	p.ID, p.CreatedAt, p.UpdatedAt = ports.ProjectID(id), fromNanos(created), fromNanos(updated)
	var rules []permissionRow
	var grants []grantRow
	if err := errors.Join(json.Unmarshal([]byte(perms), &rules), json.Unmarshal([]byte(granted), &grants),
		json.Unmarshal([]byte(roots), &p.Folders)); err != nil {
		return ports.Project{}, fmt.Errorf("sqlite: project %s: %w", id, err)
	}
	if len(p.Folders) == 0 {
		p.Folders = nil
	}
	for _, r := range rules {
		p.Permissions = append(p.Permissions, r.rule())
	}
	for _, g := range grants {
		p.ContaminatedGrants = append(p.ContaminatedGrants, g.grant())
	}
	return p, nil
}

// writeProject runs query with the project's columns, in the order of
// projectColumns, followed by extra.
func writeProject(ctx context.Context, q execQuerier, query string, p ports.Project, extra ...any) error {
	rules := make([]permissionRow, 0, len(p.Permissions))
	for _, r := range p.Permissions {
		rules = append(rules, rowOf(r))
	}
	grants := make([]grantRow, 0, len(p.ContaminatedGrants))
	for _, g := range p.ContaminatedGrants {
		grants = append(grants, grantRowOf(g))
	}
	folders := p.Folders
	if folders == nil {
		folders = []string{}
	}
	perms, err1 := json.Marshal(rules)
	granted, err2 := json.Marshal(grants)
	roots, err3 := json.Marshal(folders)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err //nolint:wrapcheck // wrapped by the callers
	}
	args := append([]any{string(p.ID), p.Name, p.Archived, string(perms), string(granted), p.Scope, string(roots),
		p.Instructions, p.Provider, p.Model, nanos(p.CreatedAt), nanos(p.UpdatedAt)}, extra...)
	_, err := q.ExecContext(ctx, query, args...)
	return err //nolint:wrapcheck // wrapped by the callers
}
