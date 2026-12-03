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
	// What a tool asks to keep of a call, as JSON: the files an email
	// carried, the level a permission request asked for.
	{name: "journal_facts", sql: `
ALTER TABLE journal ADD COLUMN facts TEXT NOT NULL DEFAULT '';
`},
	// The grant a call ran on or saved, as JSON (ADR 0079); '': none.
	{name: "journal_grant", sql: `
ALTER TABLE journal ADD COLUMN grant_record TEXT NOT NULL DEFAULT '';
`},
	// The codes of the reasons a call was confirmed one by one,
	// comma-joined (ADR 0088); '': not escalated.
	{name: "journal_escalations", sql: `
ALTER TABLE journal ADD COLUMN escalations TEXT NOT NULL DEFAULT '';
`},
	// The code of a failed call's coded error, and the state the call's
	// escalation was decided on (ADR 0005, ADR 0088); '': none.
	{name: "journal_error_state", sql: `
ALTER TABLE journal ADD COLUMN error_code TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN escalation_state TEXT NOT NULL DEFAULT '';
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

func encodeGrant(record *ports.GrantRecord) (string, error) {
	if record == nil {
		return "", nil
	}
	row := journalGrant{Tool: record.Tool, Level: record.Level, Scope: record.Scope, EvenContaminated: record.EvenContaminated,
		Constraints: rowOf(ports.PermissionRule{Constraints: record.Constraints}).Constraints}
	raw, err := json.Marshal(row)
	if err != nil {
		return "", fmt.Errorf("sqlite: journal: %w", err)
	}
	return string(raw), nil
}

func decodeGrant(encoded string) (*ports.GrantRecord, error) {
	if encoded == "" {
		return nil, nil
	}
	var row journalGrant
	if err := json.Unmarshal([]byte(encoded), &row); err != nil {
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
	database *sql.DB
	options  JournalOptions

	mu        sync.Mutex
	lastPurge time.Time
}

var _ ports.Journal = (*Journal)(nil)

// OpenJournal opens (or creates) the journal and purges expired entries.
func OpenJournal(ctx context.Context, path string, options JournalOptions) (*Journal, error) {
	if options.Retention <= 0 {
		options.Retention = DefaultRetention
	}
	if options.DetailRetention <= 0 {
		options.DetailRetention = DefaultDetailRetention
	}
	if options.DetailRetention > options.Retention {
		options.DetailRetention = options.Retention
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	database, err := open(ctx, path, journalMigrations)
	if err != nil {
		return nil, err
	}
	journal := &Journal{database: database, options: options}
	if err := journal.Purge(ctx); err != nil {
		_ = database.Close()
		return nil, err
	}
	return journal, nil
}

// Close ferme le journal.
func (journal *Journal) Close() error {
	if err := journal.database.Close(); err != nil {
		return fmt.Errorf("sqlite: fermeture du journal: %w", err)
	}
	return nil
}

// Record records an entry.
func (journal *Journal) Record(ctx context.Context, entry ports.JournalEntry) error {
	var detail sql.NullString
	if journal.options.Debug && len(entry.Detail) > 0 {
		detail = sql.NullString{String: string(entry.Detail), Valid: true}
	}
	facts := ""
	if len(entry.Facts) > 0 {
		raw, err := json.Marshal(entry.Facts)
		if err != nil {
			return fmt.Errorf("sqlite: journal: %w", err)
		}
		facts = string(raw)
	}
	grant, err := encodeGrant(entry.Grant)
	if err != nil {
		return err
	}
	when := entry.At
	if when.IsZero() {
		when = journal.options.Now()
	}
	if _, err := journal.database.ExecContext(ctx, `
INSERT INTO journal (at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, facts, grant_record, escalations,
	escalation_state, error_code, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		when.UnixNano(), string(entry.Conversation), encodeChain(entry.Chain), entry.Tool, entry.ArgsDigest,
		string(entry.Decision), string(entry.Outcome), int64(entry.Duration), strings.Join(entry.Warnings, ","), facts, grant,
		strings.Join(entry.Escalations, ","), entry.EscalationState, entry.Error, detail,
	); err != nil {
		return fmt.Errorf("sqlite: journal: %w", err)
	}
	return journal.maybePurge(ctx)
}

func (journal *Journal) maybePurge(ctx context.Context) error {
	journal.mu.Lock()
	due := journal.options.Now().Sub(journal.lastPurge) >= purgeInterval
	journal.mu.Unlock()
	if !due {
		return nil
	}
	return journal.Purge(ctx)
}

// Purge deletes entries past the retention period and erases the
// full content past its own period.
func (journal *Journal) Purge(ctx context.Context) error {
	now := journal.options.Now()
	if _, err := journal.database.ExecContext(ctx, `DELETE FROM journal WHERE at < ?`, now.Add(-journal.options.Retention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite: purging the journal: %w", err)
	}
	if _, err := journal.database.ExecContext(ctx, `UPDATE journal SET detail = NULL WHERE detail IS NOT NULL AND at < ?`,
		now.Add(-journal.options.DetailRetention).UnixNano()); err != nil {
		return fmt.Errorf("sqlite: purging the journal: %w", err)
	}
	journal.mu.Lock()
	journal.lastPurge = now
	journal.mu.Unlock()
	return nil
}

// Entries returns the entries, from most recent to oldest. conv
// empty: all conversations; zero limit: no limit.
func (journal *Journal) Entries(ctx context.Context, conversationID ports.ConversationID, limit int) ([]ports.JournalEntry, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := journal.database.QueryContext(ctx, `
SELECT at, conversation, chain, tool, args_digest, decision, outcome, duration_ns, warnings, facts, grant_record, escalations,
	escalation_state, error_code, detail FROM journal
WHERE ?1 = '' OR conversation = ?1 ORDER BY at DESC, id DESC LIMIT ?2`, string(conversationID), limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.JournalEntry
	for rows.Next() {
		var entry ports.JournalEntry
		var timestamp, duration int64
		var conversation, chain, decision, outcome, warnings, facts, grant, escalations string
		var detail sql.NullString
		if err := rows.Scan(&timestamp, &conversation, &chain, &entry.Tool, &entry.ArgsDigest, &decision, &outcome, &duration, &warnings, &facts, &grant, &escalations,
			&entry.EscalationState, &entry.Error, &detail); err != nil {
			return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
		}
		entry.At, entry.Duration = time.Unix(0, timestamp), time.Duration(duration)
		entry.Conversation, entry.Chain = ports.ConversationID(conversation), decodeChain(chain)
		entry.Decision, entry.Outcome = ports.DecisionKind(decision), ports.Outcome(outcome)
		if warnings != "" {
			entry.Warnings = strings.Split(warnings, ",")
		}
		if escalations != "" {
			entry.Escalations = strings.Split(escalations, ",")
		}
		if facts != "" {
			if err := json.Unmarshal([]byte(facts), &entry.Facts); err != nil {
				return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
			}
		}
		record, err := decodeGrant(grant)
		if err != nil {
			return nil, err
		}
		entry.Grant = record
		if detail.Valid {
			entry.Detail = json.RawMessage(detail.String)
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: reading the journal: %w", err)
	}
	return out, nil
}

// encodeChain writes the call chain in the form "agent:agent > subagent:researcher".
func encodeChain(chain []ports.Caller) string {
	parts := make([]string, len(chain))
	for i, caller := range chain {
		parts[i] = string(caller.Kind) + ":" + caller.ID
	}
	return strings.Join(parts, " > ")
}

func decodeChain(encoded string) []ports.Caller {
	if encoded == "" {
		return nil
	}
	var out []ports.Caller
	for _, name := range strings.Split(encoded, " > ") {
		kind, id, _ := strings.Cut(name, ":")
		out = append(out, ports.Caller{Kind: ports.CallerKind(kind), ID: id})
	}
	return out
}
