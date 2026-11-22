package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Durées de conservation par défaut du journal.
const (
	DefaultRetention       = 90 * 24 * time.Hour // métadonnées
	DefaultDetailRetention = 30 * 24 * time.Hour // contenu complet (mode débogage)
	purgeInterval          = time.Hour
)

// journalMigrations : le journal a sa propre base, à part des conversations.
var journalMigrations = []migration{
	{name: "journal", sql: `
CREATE TABLE journal (
	id            INTEGER PRIMARY KEY,
	at            INTEGER NOT NULL,
	conversation  TEXT    NOT NULL DEFAULT '',
	chain         TEXT    NOT NULL DEFAULT '',
	tool          TEXT    NOT NULL,
	args_digest   TEXT    NOT NULL DEFAULT '',
	decision      TEXT    NOT NULL,
	outcome       TEXT    NOT NULL,
	duration_ns   INTEGER NOT NULL DEFAULT 0,
	detail        TEXT
);
CREATE INDEX journal_at ON journal (at);
CREATE INDEX journal_conversation ON journal (conversation, at);
`},
	// The warning codes of a successful call, comma-joined (ADR 0025).
	{name: "journal_warnings", sql: `
ALTER TABLE journal ADD COLUMN warnings TEXT NOT NULL DEFAULT '';
`},
}

// JournalOptions règle le journal.
type JournalOptions struct {
	// Debug conserve le contenu complet des appels (Detail). Hors mode
	// débogage, seules les métadonnées sont enregistrées, même si l'appelant
	// fournit un détail.
	Debug bool
	// Retention : durée de conservation des entrées ; zéro : DefaultRetention.
	Retention time.Duration
	// DetailRetention : durée de conservation du contenu complet ; zéro :
	// DefaultDetailRetention.
	DetailRetention time.Duration
	// Now remplace l'horloge (tests) ; nil : time.Now.
	Now func() time.Time
}

// Journal est le journal des actions, dans sa propre base SQLite. Les entrées
// au-delà de la durée de conservation sont purgées automatiquement : à
// l'ouverture, puis au plus une fois par heure lors d'un enregistrement.
type Journal struct {
	db   *sql.DB
	opts JournalOptions

	mu        sync.Mutex
	lastPurge time.Time
}

var _ ports.Journal = (*Journal)(nil)

// OpenJournal ouvre (ou crée) le journal et purge les entrées périmées.
func OpenJournal(ctx context.Context, path string, opts JournalOptions) (*Journal, error) {
	if opts.Retention <= 0 {
		opts.Retention = DefaultRetention
	}
	if opts.DetailRetention <= 0 {
		opts.DetailRetention = DefaultDetailRetention
	}
	if opts.DetailRetention > opts.Retention {
		opts.DetailRetention = opts.Retention
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	db, err := open(ctx, path, journalMigrations)
	if err != nil {
		return nil, err
	}
	j := &Journal{db: db, opts: opts}
	if err := j.Purge(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return j, nil
}

// Close ferme le journal.
func (j *Journal) Close() error {
	if err := j.db.Close(); err != nil {
		return fmt.Errorf("sqlite : fermeture du journal : %w", err)
	}
	return nil
}

// Record enregistre une entrée.
func (j *Journal) Record(ctx context.Context, e ports.JournalEntry) error {
	var detail sql.NullString
	if j.opts.Debug && len(e.Detail) > 0 {
		detail = sql.NullString{String: string(e.Detail), Valid: true}
	}
	at := e.At
	if at.IsZero() {
		at = j.opts.Now()
	}
	if _, err := j.db.ExecContext(ctx, `
INSERT INTO journal (at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		at.UnixNano(), string(e.Conversation), encodeChain(e.Chain), e.Tool, e.ArgsDigest,
		string(e.Decision), string(e.Outcome), int64(e.Duration), strings.Join(e.Warnings, ","), detail,
	); err != nil {
		return fmt.Errorf("sqlite : journal : %w", err)
	}
	return j.maybePurge(ctx)
}

func (j *Journal) maybePurge(ctx context.Context) error {
	j.mu.Lock()
	due := j.opts.Now().Sub(j.lastPurge) >= purgeInterval
	j.mu.Unlock()
	if !due {
		return nil
	}
	return j.Purge(ctx)
}

// Purge supprime les entrées au-delà de la durée de conservation et efface le
// contenu complet au-delà de sa propre durée.
func (j *Journal) Purge(ctx context.Context) error {
	now := j.opts.Now()
	if _, err := j.db.ExecContext(ctx, `DELETE FROM journal WHERE at < ?`, now.Add(-j.opts.Retention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite : purge du journal : %w", err)
	}
	if _, err := j.db.ExecContext(ctx, `UPDATE journal SET detail = NULL WHERE detail IS NOT NULL AND at < ?`,
		now.Add(-j.opts.DetailRetention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite : purge du journal : %w", err)
	}
	j.mu.Lock()
	j.lastPurge = now
	j.mu.Unlock()
	return nil
}

// Entries renvoie les entrées, des plus récentes aux plus anciennes. conv
// vide : toutes les conversations ; limit nul : aucune limite.
func (j *Journal) Entries(ctx context.Context, conv ports.ConversationID, limit int) ([]ports.JournalEntry, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := j.db.QueryContext(ctx, `
SELECT at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, detail FROM journal
WHERE ?1 = '' OR conversation = ?1 ORDER BY at DESC, id DESC LIMIT ?2`, string(conv), limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite : lecture du journal : %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.JournalEntry
	for rows.Next() {
		var e ports.JournalEntry
		var at, dur int64
		var conversation, chain, decision, outcome, warnings string
		var detail sql.NullString
		if err := rows.Scan(&at, &conversation, &chain, &e.Tool, &e.ArgsDigest, &decision, &outcome, &dur, &warnings, &detail); err != nil {
			return nil, fmt.Errorf("sqlite : lecture du journal : %w", err)
		}
		e.At, e.Duration = time.Unix(0, at), time.Duration(dur)
		e.Conversation, e.Chain = ports.ConversationID(conversation), decodeChain(chain)
		e.Decision, e.Outcome = ports.DecisionKind(decision), ports.Outcome(outcome)
		if warnings != "" {
			e.Warnings = strings.Split(warnings, ",")
		}
		if detail.Valid {
			e.Detail = json.RawMessage(detail.String)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite : lecture du journal : %w", err)
	}
	return out, nil
}

// encodeChain écrit la chaîne d'appel sous la forme « agent:agent > plugin:docker ».
func encodeChain(chain []ports.Caller) string {
	parts := make([]string, len(chain))
	for i, c := range chain {
		parts[i] = string(c.Kind) + ":" + c.ID
	}
	return strings.Join(parts, " > ")
}

func decodeChain(s string) []ports.Caller {
	if s == "" {
		return nil
	}
	var out []ports.Caller
	for _, p := range strings.Split(s, " > ") {
		kind, id, _ := strings.Cut(p, ":")
		out = append(out, ports.Caller{Kind: ports.CallerKind(kind), ID: id})
	}
	return out
}
