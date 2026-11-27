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

// Default retention periods of the journal.
const (
	DefaultRetention       = 90 * 24 * time.Hour // metadata
	DefaultDetailRetention = 30 * 24 * time.Hour // full content (debug mode)
	purgeInterval          = time.Hour
)

// journalMigrations: the journal has its own database, separate from the conversations.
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
	// What a tool asks to keep of a call, as JSON (ADR 0054): the bash
	// tool's script, exit code and output size.
	{name: "journal_facts", sql: `
ALTER TABLE journal ADD COLUMN facts TEXT NOT NULL DEFAULT '';
`},
	// The grant a call ran on or saved, as JSON (ADR 0079); '': none.
	{name: "journal_grant", sql: `
ALTER TABLE journal ADD COLUMN grant_record TEXT NOT NULL DEFAULT '';
`},
}

// journalGrant is the stored form of a ports.GrantRecord: metadata only;
// its constraints are stored as a rule's (constraintsRow).
type journalGrant struct {
	Tool             string                `json:"tool"`
	Level            ports.PermissionLevel `json:"level"`
	Scope            ports.Scope           `json:"scope"`
	EvenContaminated bool                  `json:"even_contaminated,omitempty"`
	Constraints      *constraintsRow       `json:"constraints,omitempty"`
}

func encodeGrant(g *ports.GrantRecord) (string, error) {
	if g == nil {
		return "", nil
	}
	row := journalGrant{Tool: g.Tool, Level: g.Level, Scope: g.Scope, EvenContaminated: g.EvenContaminated,
		Constraints: rowOf(ports.PermissionRule{Constraints: g.Constraints}).Constraints}
	raw, err := json.Marshal(row)
	if err != nil {
		return "", fmt.Errorf("sqlite: journal: %w", err)
	}
	return string(raw), nil
}

func decodeGrant(s string) (*ports.GrantRecord, error) {
	if s == "" {
		return nil, nil
	}
	var row journalGrant
	if err := json.Unmarshal([]byte(s), &row); err != nil {
		return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
	}
	return &ports.GrantRecord{Tool: row.Tool, Level: row.Level, Scope: row.Scope, EvenContaminated: row.EvenContaminated,
		Constraints: permissionRow{Constraints: row.Constraints}.rule().Constraints}, nil
}

// JournalOptions configures the journal.
type JournalOptions struct {
	// Debug keeps the full content of calls (Detail). Outside
	// debug mode, only metadata is recorded, even if the caller
	// provides a detail.
	Debug bool
	// Retention: how long entries are kept; zero: DefaultRetention.
	Retention time.Duration
	// DetailRetention: how long the full content is kept; zero:
	// DefaultDetailRetention.
	DetailRetention time.Duration
	// Now remplace l'horloge (tests) ; nil : time.Now.
	Now func() time.Time
}

// Journal is the action journal, in its own SQLite database. Entries
// past the retention period are purged automatically: at
// opening, then at most once an hour when recording.
type Journal struct {
	db   *sql.DB
	opts JournalOptions

	mu        sync.Mutex
	lastPurge time.Time
}

var _ ports.Journal = (*Journal)(nil)

// OpenJournal opens (or creates) the journal and purges expired entries.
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
		return fmt.Errorf("sqlite: fermeture du journal: %w", err)
	}
	return nil
}

// Record records an entry.
func (j *Journal) Record(ctx context.Context, e ports.JournalEntry) error {
	var detail sql.NullString
	if j.opts.Debug && len(e.Detail) > 0 {
		detail = sql.NullString{String: string(e.Detail), Valid: true}
	}
	facts := ""
	if len(e.Facts) > 0 {
		raw, err := json.Marshal(e.Facts)
		if err != nil {
			return fmt.Errorf("sqlite: journal: %w", err)
		}
		facts = string(raw)
	}
	grant, err := encodeGrant(e.Grant)
	if err != nil {
		return err
	}
	at := e.At
	if at.IsZero() {
		at = j.opts.Now()
	}
	if _, err := j.db.ExecContext(ctx, `
INSERT INTO journal (at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, facts, grant_record, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		at.UnixNano(), string(e.Conversation), encodeChain(e.Chain), e.Tool, e.ArgsDigest,
		string(e.Decision), string(e.Outcome), int64(e.Duration), strings.Join(e.Warnings, ","), facts, grant, detail,
	); err != nil {
		return fmt.Errorf("sqlite: journal: %w", err)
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

// Purge deletes entries past the retention period and erases the
// full content past its own period.
func (j *Journal) Purge(ctx context.Context) error {
	now := j.opts.Now()
	if _, err := j.db.ExecContext(ctx, `DELETE FROM journal WHERE at < ?`, now.Add(-j.opts.Retention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite: purging the journal: %w", err)
	}
	if _, err := j.db.ExecContext(ctx, `UPDATE journal SET detail = NULL WHERE detail IS NOT NULL AND at < ?`,
		now.Add(-j.opts.DetailRetention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite: purging the journal: %w", err)
	}
	j.mu.Lock()
	j.lastPurge = now
	j.mu.Unlock()
	return nil
}

// Entries returns the entries, from most recent to oldest. conv
// empty: all conversations; zero limit: no limit.
func (j *Journal) Entries(ctx context.Context, conv ports.ConversationID, limit int) ([]ports.JournalEntry, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := j.db.QueryContext(ctx, `
SELECT at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, facts, grant_record, detail FROM journal
WHERE ?1 = '' OR conversation = ?1 ORDER BY at DESC, id DESC LIMIT ?2`, string(conv), limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.JournalEntry
	for rows.Next() {
		var e ports.JournalEntry
		var at, dur int64
		var conversation, chain, decision, outcome, warnings, facts, grant string
		var detail sql.NullString
		if err := rows.Scan(&at, &conversation, &chain, &e.Tool, &e.ArgsDigest, &decision, &outcome, &dur, &warnings, &facts, &grant, &detail); err != nil {
			return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
		}
		e.At, e.Duration = time.Unix(0, at), time.Duration(dur)
		e.Conversation, e.Chain = ports.ConversationID(conversation), decodeChain(chain)
		e.Decision, e.Outcome = ports.DecisionKind(decision), ports.Outcome(outcome)
		if warnings != "" {
			e.Warnings = strings.Split(warnings, ",")
		}
		if facts != "" {
			if err := json.Unmarshal([]byte(facts), &e.Facts); err != nil {
				return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
			}
		}
		g, err := decodeGrant(grant)
		if err != nil {
			return nil, err
		}
		e.Grant = g
		if detail.Valid {
			e.Detail = json.RawMessage(detail.String)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
	}
	return out, nil
}

// encodeChain writes the call chain in the form "agent:agent > plugin:docker".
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
