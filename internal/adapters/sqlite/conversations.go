package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// Store is the main database: conversations and usage.
type Store struct {
	database *sql.DB
}

var _ ports.ConversationStore = (*Store)(nil)

// Open opens (or creates) the main database and applies its migrations. path
// is ":memory:" for an in-memory database.
func Open(ctx context.Context, path string) (*Store, error) {
	database, err := open(ctx, path, migrations)
	if err != nil {
		return nil, err
	}
	return &Store{database: database}, nil
}

// Close closes the database.
func (store *Store) Close() error {
	if err := store.database.Close(); err != nil {
		return fmt.Errorf("sqlite: fermeture: %w", err)
	}
	return nil
}

// Save stores the complete conversation: messages, tool calls and
// their results, summary, tainted state. Pinning is not modified, nor a
// title already stored, nor whether the user chose it: they change through
// SetTitle and ReplaceTitle.
func (store *Store) Save(ctx context.Context, conversation ports.Conversation) error {
	if conversation.ID == "" {
		return errors.New("sqlite: conversation without an identifier")
	}
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	var summaryText sql.NullString
	var summaryCovers, summaryAt sql.NullInt64
	if conversation.Summary != nil {
		summaryText = sql.NullString{String: conversation.Summary.Text, Valid: true}
		summaryCovers = sql.NullInt64{Int64: int64(conversation.Summary.Covers), Valid: true}
		summaryAt = sql.NullInt64{Int64: unixNano(conversation.Summary.CreatedAt), Valid: true}
	}
	if _, err := transaction.ExecContext(ctx, `
INSERT INTO conversations (id, title, contaminated, incognito, provider, model, summary_text, summary_covers, summary_created_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
	-- A title once stored changes through SetTitle and ReplaceTitle alone:
	-- a request saving its messages never brings back an older one.
	title = CASE WHEN conversations.title = '' THEN excluded.title ELSE conversations.title END,
	-- A tainted conversation stays so, even if the caller forgets it.
	contaminated = MAX(conversations.contaminated, excluded.contaminated),
	-- An incognito conversation stays so: its status is fixed at creation.
	incognito = MAX(conversations.incognito, excluded.incognito),
	provider = excluded.provider,
	model = excluded.model,
	summary_text = excluded.summary_text,
	summary_covers = excluded.summary_covers,
	summary_created_at = excluded.summary_created_at,
	updated_at = excluded.updated_at`,
		string(conversation.ID), conversation.Title, conversation.Contaminated, conversation.Incognito, conversation.Provider, conversation.Model, summaryText, summaryCovers, summaryAt, unixNano(conversation.CreatedAt), unixNano(conversation.UpdatedAt),
	); err != nil {
		return fmt.Errorf("sqlite: conversation %s: %w", conversation.ID, err)
	}

	statement, err := transaction.PrepareContext(ctx, `
INSERT INTO messages (conversation_id, seq, role, origin, parts, body, at, usage) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (conversation_id, seq) DO UPDATE SET
	role = excluded.role, origin = excluded.origin, parts = excluded.parts, body = excluded.body, at = excluded.at,
	usage = excluded.usage
WHERE messages.parts <> excluded.parts OR messages.role <> excluded.role OR messages.origin <> excluded.origin
	OR messages.at <> excluded.at OR messages.usage IS NOT excluded.usage`)
	if err != nil {
		return fmt.Errorf("sqlite: messages: %w", err)
	}
	defer func() { _ = statement.Close() }()
	for i, message := range conversation.Messages {
		parts, err := encodeParts(message.Parts)
		if err != nil {
			return fmt.Errorf("sqlite: message %d: %w", i, err)
		}
		usage, err := encodeUsage(message.Usage)
		if err != nil {
			return fmt.Errorf("sqlite: message %d: %w", i, err)
		}
		if _, err := statement.ExecContext(ctx, string(conversation.ID), i, string(message.Role), string(message.Origin), string(parts), searchableText(message), unixNano(message.At), usage); err != nil {
			return fmt.Errorf("sqlite: message %d: %w", i, err)
		}
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM messages WHERE conversation_id = ? AND seq >= ?`, string(conversation.ID), len(conversation.Messages)); err != nil {
		return fmt.Errorf("sqlite: messages: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("sqlite: validation: %w", err)
	}
	return nil
}

// Load reloads a complete conversation.
func (store *Store) Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error) {
	conversation := ports.Conversation{ID: id}
	var summaryText sql.NullString
	var summaryCovers, summaryAt sql.NullInt64
	var created, updated int64
	err := store.database.QueryRowContext(ctx, `
SELECT title, title_by_user, contaminated, incognito, provider, model, summary_text, summary_covers, summary_created_at, created_at, updated_at
FROM conversations WHERE id = ?`, string(id)).Scan(
		&conversation.Title, &conversation.TitleByUser, &conversation.Contaminated, &conversation.Incognito, &conversation.Provider, &conversation.Model, &summaryText, &summaryCovers, &summaryAt, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Conversation{}, fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
	}
	if err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite: conversation %s: %w", id, err)
	}
	conversation.CreatedAt, conversation.UpdatedAt = fromUnixNano(created), fromUnixNano(updated)
	if summaryText.Valid {
		conversation.Summary = &ports.Summary{Text: summaryText.String, Covers: int(summaryCovers.Int64), CreatedAt: fromUnixNano(summaryAt.Int64)}
	}

	rows, err := store.database.QueryContext(ctx, `SELECT role, origin, parts, at, usage FROM messages WHERE conversation_id = ? ORDER BY seq`, string(id))
	if err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite: messages de %s: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role, origin, raw string
		var timestamp int64
		var usage sql.NullString
		if err := rows.Scan(&role, &origin, &raw, &timestamp, &usage); err != nil {
			return ports.Conversation{}, fmt.Errorf("sqlite: messages de %s: %w", id, err)
		}
		parts, err := decodeParts([]byte(raw))
		if err != nil {
			return ports.Conversation{}, fmt.Errorf("sqlite: messages de %s: %w", id, err)
		}
		message := ports.Message{Role: ports.Role(role), Origin: ports.Origin(origin), Parts: parts, At: fromUnixNano(timestamp)}
		if message.Usage, err = decodeUsage(usage); err != nil {
			return ports.Conversation{}, fmt.Errorf("sqlite: messages de %s: %w", id, err)
		}
		conversation.Messages = append(conversation.Messages, message)
	}
	if err := rows.Err(); err != nil {
		return ports.Conversation{}, fmt.Errorf("sqlite: messages de %s: %w", id, err)
	}
	return conversation, nil
}

// List returns the conversations, pinned first, then the most recent.
func (store *Store) List(ctx context.Context) ([]ports.ConversationSummary, error) {
	rows, err := store.database.QueryContext(ctx, `
SELECT id, title, pinned, contaminated, incognito, updated_at FROM conversations
ORDER BY pinned DESC, updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: liste: %w", err)
	}
	return scanSummaries(rows, false)
}

func scanSummaries(rows *sql.Rows, snippet bool) ([]ports.ConversationSummary, error) {
	defer func() { _ = rows.Close() }()
	var out []ports.ConversationSummary
	for rows.Next() {
		var summary ports.ConversationSummary
		var id string
		var updated int64
		dest := []any{&id, &summary.Title, &summary.Pinned, &summary.Contaminated, &summary.Incognito, &updated}
		if snippet {
			dest = append(dest, &summary.Snippet)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("sqlite: conversations: %w", err)
		}
		summary.ID, summary.UpdatedAt = ports.ConversationID(id), fromUnixNano(updated)
		out = append(out, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: conversations: %w", err)
	}
	return out, nil
}

// SetPinned pins or unpins a conversation.
func (store *Store) SetPinned(ctx context.Context, id ports.ConversationID, pinned bool) error {
	result, err := store.database.ExecContext(ctx, `UPDATE conversations SET pinned = ? WHERE id = ?`, pinned, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: pinning %s: %w", id, err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
	}
	return nil
}

// SetTitle sets the title the user chose.
func (store *Store) SetTitle(ctx context.Context, id ports.ConversationID, title string) error {
	result, err := store.database.ExecContext(ctx, `UPDATE conversations SET title = ?, title_by_user = 1 WHERE id = ?`, title, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: renaming %s: %w", id, err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
	}
	return nil
}

// ReplaceTitle replaces a title the user did not choose that is still from,
// in one statement: a rename in between wins.
func (store *Store) ReplaceTitle(ctx context.Context, id ports.ConversationID, from, title string) (bool, error) {
	result, err := store.database.ExecContext(ctx, `
UPDATE conversations SET title = ? WHERE id = ? AND title_by_user = 0 AND title = ?`, title, string(id), from)
	if err != nil {
		return false, fmt.Errorf("sqlite: titling %s: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("sqlite: titling %s: %w", id, err)
	}
	if affected > 0 {
		return true, nil
	}
	var exists bool
	if err := store.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM conversations WHERE id = ?)`, string(id)).Scan(&exists); err != nil {
		return false, fmt.Errorf("sqlite: titling %s: %w", id, err)
	}
	if !exists {
		return false, fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
	}
	return false, nil
}

// attachmentRefs are the blobs the stored parts reference: the bytes of
// each attachment ("ref"), the derived text of one sent as its summary, and
// the transcript of an audio or video, with the conversation of their
// message ("conv").
const attachmentRefs = `
SELECT messages.conversation_id AS conv, json_extract(p.value, '$.id') AS ref
FROM messages, json_each(messages.parts) AS p
WHERE json_extract(p.value, '$.type') = '` + partAttachment + `'
UNION ALL
SELECT messages.conversation_id, json_extract(p.value, '$.derived.id')
FROM messages, json_each(messages.parts) AS p
WHERE json_extract(p.value, '$.type') = '` + partAttachment + `' AND json_extract(p.value, '$.derived.id') IS NOT NULL
UNION ALL
SELECT messages.conversation_id, json_extract(p.value, '$.transcript.id')
FROM messages, json_each(messages.parts) AS p
WHERE json_extract(p.value, '$.type') = '` + partAttachment + `' AND json_extract(p.value, '$.transcript.id') IS NOT NULL`

// attachmentIDs lists the distinct blobs the parts reference, among those a
// condition on attachmentRefs selects (its "WHERE": conv, ref).
const attachmentIDs = `SELECT DISTINCT ref FROM (` + attachmentRefs + `) WHERE `

// Delete removes a conversation, its messages and the records of its
// artifacts (never their files), and returns the ids of its
// attachments (and of their derived texts) that no remaining message
// references. Both happen in one
// transaction: the list matches the base the deletion left.
func (store *Store) Delete(ctx context.Context, id ports.ConversationID) ([]string, error) {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite: transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	referenced, err := queryStrings(ctx, transaction, attachmentIDs+`conv = ?`, string(id))
	if err != nil {
		return nil, fmt.Errorf("sqlite: attachments of %s: %w", id, err)
	}
	result, err := transaction.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, string(id))
	if err != nil {
		return nil, fmt.Errorf("sqlite: deleting %s: %w", id, err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return nil, fmt.Errorf("sqlite: %s: %w", id, ports.ErrConversationNotFound)
	}
	// Its artifacts' records go with it; their files stay (ADR 0088).
	if _, err := transaction.ExecContext(ctx, `DELETE FROM artifacts WHERE conversation_id = ?`, string(id)); err != nil {
		return nil, fmt.Errorf("sqlite: artifacts of %s: %w", id, err)
	}
	var orphans []string
	for _, attachmentID := range referenced {
		var still bool
		if err := transaction.QueryRowContext(ctx, `SELECT EXISTS (`+attachmentIDs+`ref = ?)`, attachmentID).Scan(&still); err != nil {
			return nil, fmt.Errorf("sqlite: attachment %s: %w", attachmentID, err)
		}
		if !still {
			orphans = append(orphans, attachmentID)
		}
	}
	if err := transaction.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: validation: %w", err)
	}
	return orphans, nil
}

// AttachmentIDs returns the distinct ids of the attachments the saved
// messages reference, derived texts (summaries, transcripts) included.
func (store *Store) AttachmentIDs(ctx context.Context) ([]string, error) {
	ids, err := queryStrings(ctx, store.database, attachmentIDs+`1`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: attachments: %w", err)
	}
	return ids, nil
}

// SavedSummary returns the first summary a saved message sent of the
// attachment id, nil if none.
func (store *Store) SavedSummary(ctx context.Context, id string) (*ports.AttachmentDerived, error) {
	rawValues, err := queryStrings(ctx, store.database, `
SELECT json_extract(p.value, '$.derived') FROM messages, json_each(messages.parts) AS p
WHERE json_extract(p.value, '$.type') = '`+partAttachment+`' AND json_extract(p.value, '$.id') = ?
AND json_extract(p.value, '$.derived.mode') = '`+string(ports.DerivedSummary)+`' LIMIT 1`, id)
	if err != nil {
		return nil, fmt.Errorf("sqlite: summary of %s: %w", id, err)
	}
	if len(rawValues) == 0 {
		return nil, nil
	}
	var derived storedDerived
	if err := json.Unmarshal([]byte(rawValues[0]), &derived); err != nil {
		return nil, fmt.Errorf("sqlite: summary of %s: %w", id, err)
	}
	return derived.derived(), nil
}

// SavedTranscript returns the transcript a saved message keeps of the
// attachment id, nil if none.
func (store *Store) SavedTranscript(ctx context.Context, id string) (*ports.AttachmentTranscript, error) {
	rawValues, err := queryStrings(ctx, store.database, `
SELECT json_extract(p.value, '$.transcript') FROM messages, json_each(messages.parts) AS p
WHERE json_extract(p.value, '$.type') = '`+partAttachment+`' AND json_extract(p.value, '$.id') = ?
AND json_extract(p.value, '$.transcript.id') IS NOT NULL LIMIT 1`, id)
	if err != nil {
		return nil, fmt.Errorf("sqlite: transcript of %s: %w", id, err)
	}
	if len(rawValues) == 0 {
		return nil, nil
	}
	var transcript storedTranscript
	if err := json.Unmarshal([]byte(rawValues[0]), &transcript); err != nil {
		return nil, fmt.Errorf("sqlite: transcript of %s: %w", id, err)
	}
	return transcript.transcript(), nil
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, arguments ...any) (*sql.Rows, error)
}

func queryStrings(ctx context.Context, querier querier, query string, arguments ...any) ([]string, error) {
	rows, err := querier.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	return out, nil
}

type storedUsage struct {
	Provider         string  `json:"provider,omitempty"`
	Model            string  `json:"model,omitempty"`
	InputTokens      int     `json:"in"`
	OutputTokens     int     `json:"out"`
	CacheReadTokens  int     `json:"cache_read,omitempty"`
	CacheWriteTokens int     `json:"cache_write,omitempty"`
	Cost             float64 `json:"cost"`
	Reported         bool    `json:"reported,omitempty"`
	Priced           bool    `json:"priced,omitempty"`
	Local            bool    `json:"local,omitempty"`
	SkillTokens      int     `json:"skills,omitempty"`
}

func encodeUsage(usage *ports.MessageUsage) (sql.NullString, error) {
	if usage == nil {
		return sql.NullString{}, nil
	}
	encoded, err := json.Marshal(storedUsage(*usage))
	if err != nil {
		return sql.NullString{}, fmt.Errorf("usage: %w", err)
	}
	return sql.NullString{String: string(encoded), Valid: true}, nil
}

func decodeUsage(value sql.NullString) (*ports.MessageUsage, error) {
	if !value.Valid || value.String == "" {
		return nil, nil
	}
	var stored storedUsage
	if err := json.Unmarshal([]byte(value.String), &stored); err != nil {
		return nil, fmt.Errorf("usage: %w", err)
	}
	usage := ports.MessageUsage(stored)
	return &usage, nil
}
