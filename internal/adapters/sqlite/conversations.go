package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// Store est la base principale : conversations et consommation.
type Store struct {
	db *sql.DB
}

var _ ports.ConversationStore = (*Store)(nil)

// Open ouvre (ou crée) la base principale et applique ses migrations. path
// vaut « :memory: » pour une base en mémoire.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := open(ctx, path, migrations)
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close ferme la base.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("sqlite : fermeture : %w", err)
	}
	return nil
}

// Save enregistre la conversation complète : messages, appels d'outils et
// leurs résultats, résumé, état contaminé. L'épinglage n'est pas modifié.
func (s *Store) Save(ctx context.Context, c ports.Conversation) error {
	if c.ID == "" {
		return errors.New("sqlite : conversation sans identifiant")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite : transaction : %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sumText sql.NullString
	var sumCovers, sumAt sql.NullInt64
	if c.Summary != nil {
		sumText = sql.NullString{String: c.Summary.Text, Valid: true}
		sumCovers = sql.NullInt64{Int64: int64(c.Summary.Covers), Valid: true}
		sumAt = sql.NullInt64{Int64: nanos(c.Summary.CreatedAt), Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO conversations (id, title, contaminated, provider, model, summary_text, summary_covers, summary_created_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
	title = excluded.title,
	-- Une conversation contaminée le reste, même si l'appelant l'oublie.
	contaminated = MAX(conversations.contaminated, excluded.contaminated),
	provider = excluded.provider,
	model = excluded.model,
	summary_text = excluded.summary_text,
	summary_covers = excluded.summary_covers,
	summary_created_at = excluded.summary_created_at,
	updated_at = excluded.updated_at`,
		string(c.ID), c.Title, c.Contaminated, c.Provider, c.Model, sumText, sumCovers, sumAt, nanos(c.CreatedAt), nanos(c.UpdatedAt),
	); err != nil {
		return fmt.Errorf("sqlite : conversation %s : %w", c.ID, err)
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO messages (conversation_id, seq, role, origin, parts, body) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (conversation_id, seq) DO UPDATE SET
	role = excluded.role, origin = excluded.origin, parts = excluded.parts, body = excluded.body
WHERE messages.parts <> excluded.parts OR messages.role <> excluded.role OR messages.origin <> excluded.origin`)
	if err != nil {
		return fmt.Errorf("sqlite : messages : %w", err)
	}
	defer func() { _ = stmt.Close() }()
	for i, m := range c.Messages {
		parts, err := encodeParts(m.Parts)
		if err != nil {
			return fmt.Errorf("sqlite : message %d : %w", i, err)
		}
		if _, err := stmt.ExecContext(ctx, string(c.ID), i, string(m.Role), string(m.Origin), string(parts), searchableText(m)); err != nil {
			return fmt.Errorf("sqlite : message %d : %w", i, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE conversation_id = ? AND seq >= ?`, string(c.ID), len(c.Messages)); err != nil {
		return fmt.Errorf("sqlite : messages : %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite : validation : %w", err)
	}
	return nil
}

// Load recharge une conversation complète.
func (s *Store) Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error) {
	c := ports.Conversation{ID: id}
	var sumText sql.NullString
	var sumCovers, sumAt sql.NullInt64
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT title, contaminated, provider, model, summary_text, summary_covers, summary_created_at, created_at, updated_at
FROM conversations WHERE id = ?`, string(id)).Scan(
		&c.Title, &c.Contaminated, &c.Provider, &c.Model, &sumText, &sumCovers, &sumAt, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Conversation{}, fmt.Errorf("sqlite : %s : %w", id, ports.ErrConversationNotFound)
	}
	if err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite : conversation %s : %w", id, err)
	}
	c.CreatedAt, c.UpdatedAt = fromNanos(created), fromNanos(updated)
	if sumText.Valid {
		c.Summary = &ports.Summary{Text: sumText.String, Covers: int(sumCovers.Int64), CreatedAt: fromNanos(sumAt.Int64)}
	}

	rows, err := s.db.QueryContext(ctx, `SELECT role, origin, parts FROM messages WHERE conversation_id = ? ORDER BY seq`, string(id))
	if err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite : messages de %s : %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role, origin, raw string
		if err := rows.Scan(&role, &origin, &raw); err != nil {
			return ports.Conversation{}, fmt.Errorf("sqlite : messages de %s : %w", id, err)
		}
		parts, err := decodeParts([]byte(raw))
		if err != nil {
			return ports.Conversation{}, fmt.Errorf("sqlite : messages de %s : %w", id, err)
		}
		c.Messages = append(c.Messages, ports.Message{Role: ports.Role(role), Origin: ports.Origin(origin), Parts: parts})
	}
	if err := rows.Err(); err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite : messages de %s : %w", id, err)
	}
	return c, nil
}

// List renvoie les conversations, épinglées d'abord, puis les plus récentes.
func (s *Store) List(ctx context.Context) ([]ports.ConversationSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, title, pinned, contaminated, updated_at FROM conversations
ORDER BY pinned DESC, updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("sqlite : liste : %w", err)
	}
	return scanSummaries(rows, false)
}

// Search cherche le texte dans les titres et les messages.
func (s *Store) Search(ctx context.Context, query string) ([]ports.ConversationSummary, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return s.List(ctx)
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	rows, err := s.db.QueryContext(ctx, `
SELECT c.id, c.title, c.pinned, c.contaminated, c.updated_at, '' FROM conversations c
WHERE c.title LIKE ?1 ESCAPE '\'
   OR EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id AND m.body LIKE ?1 ESCAPE '\')
ORDER BY c.updated_at DESC`, like)
	if err != nil {
		return nil, fmt.Errorf("sqlite : recherche : %w", err)
	}
	return scanSummaries(rows, true)
}

func scanSummaries(rows *sql.Rows, snippet bool) ([]ports.ConversationSummary, error) {
	defer func() { _ = rows.Close() }()
	var out []ports.ConversationSummary
	for rows.Next() {
		var c ports.ConversationSummary
		var id string
		var updated int64
		dest := []any{&id, &c.Title, &c.Pinned, &c.Contaminated, &updated}
		if snippet {
			dest = append(dest, &c.Snippet)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("sqlite : conversations : %w", err)
		}
		c.ID, c.UpdatedAt = ports.ConversationID(id), fromNanos(updated)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite : conversations : %w", err)
	}
	return out, nil
}

// SetPinned épingle ou désépingle une conversation.
func (s *Store) SetPinned(ctx context.Context, id ports.ConversationID, pinned bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET pinned = ? WHERE id = ?`, pinned, string(id))
	if err != nil {
		return fmt.Errorf("sqlite : épinglage de %s : %w", id, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("sqlite : %s : %w", id, ports.ErrConversationNotFound)
	}
	return nil
}
