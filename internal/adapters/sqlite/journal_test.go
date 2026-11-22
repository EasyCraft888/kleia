package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func openJournal(t *testing.T, opts JournalOptions) (*Journal, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal", "journal.db")
	j, err := OpenJournal(context.Background(), path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j, path
}

func entry(at time.Time) ports.JournalEntry {
	return ports.JournalEntry{
		At: at, Conversation: "c1", Tool: "email.send",
		ArgsDigest: "sha256:5e0f4bd4a7c6b0d2b8c1a4f0e6d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3a",
		Chain:      []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerPlugin, ID: "docker"}},
		Decision:   ports.DecisionApproved, Outcome: ports.OutcomeSuccess, Duration: 1200 * time.Millisecond,
		Warnings: []string{"email.sent_copy_failed", "email.other"},
		Detail:   json.RawMessage(`{"body":"Bonjour Claire"}`),
	}
}

func TestJournalMetadataOnlyByDefault(t *testing.T) {
	c := &clock{time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)}
	j, _ := openJournal(t, JournalOptions{Now: c.now})
	ctx := context.Background()
	if err := j.Record(ctx, entry(c.t)); err != nil {
		t.Fatal(err)
	}
	got, err := j.Entries(ctx, "", 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	want := entry(c.t)
	want.Detail = nil
	got[0].At = got[0].At.UTC()
	if !reflect.DeepEqual(got[0], want) {
		t.Fatalf("entrée = %+v\nattendu %+v", got[0], want)
	}
}

func TestJournalDetailInDebugMode(t *testing.T) {
	c := &clock{time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)}
	j, _ := openJournal(t, JournalOptions{Debug: true, Now: c.now})
	ctx := context.Background()
	if err := j.Record(ctx, entry(c.t)); err != nil {
		t.Fatal(err)
	}
	got, _ := j.Entries(ctx, "c1", 10)
	if len(got) != 1 || string(got[0].Detail) != `{"body":"Bonjour Claire"}` {
		t.Fatalf("détail = %s", got[0].Detail)
	}
}

func TestJournalPurgesAutomatically(t *testing.T) {
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	c := &clock{start}
	j, path := openJournal(t, JournalOptions{Debug: true, Retention: 10 * 24 * time.Hour, DetailRetention: 2 * 24 * time.Hour, Now: c.now})
	ctx := context.Background()
	for _, d := range []int{0, 5, 9} { // jours
		c.t = start.Add(time.Duration(d) * 24 * time.Hour)
		if err := j.Record(ctx, entry(c.t)); err != nil {
			t.Fatal(err)
		}
	}
	// Jour 12 : l'entrée du jour 0 dépasse 10 jours ; le détail du jour 9
	// dépasse 2 jours. La purge passe au prochain enregistrement.
	c.t = start.Add(12 * 24 * time.Hour)
	if err := j.Record(ctx, entry(c.t)); err != nil {
		t.Fatal(err)
	}
	got, _ := j.Entries(ctx, "", 0)
	if len(got) != 3 {
		t.Fatalf("%d entrées, attendu 3 (jours 5, 9 et 12)", len(got))
	}
	for _, e := range got {
		hasDetail := len(e.Detail) > 0
		if recent := e.At.Equal(c.t); hasDetail != recent {
			t.Errorf("entrée du %v : détail présent = %v", e.At.UTC(), hasDetail)
		}
	}

	// À l'ouverture aussi.
	_ = j.Close()
	c.t = start.Add(30 * 24 * time.Hour)
	j2, err := OpenJournal(ctx, path, JournalOptions{Retention: 10 * 24 * time.Hour, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j2.Close() }()
	if got, _ := j2.Entries(ctx, "", 0); len(got) != 0 {
		t.Fatalf("%d entrées après réouverture, attendu 0", len(got))
	}
}

// TestJournalWarningsMigration: a journal written before the warnings
// column (ADR 0018) is migrated in place; its rows read back without
// warnings, and new rows keep theirs.
func TestJournalWarningsMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "journal.db")
	old, err := open(ctx, path, journalMigrations[:1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO journal (at, tool, args_digest, decision, outcome) VALUES (1, 'notes.read', '{"path":"a"}', 'auto', 'success')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	c := &clock{time.Unix(0, 2)}
	j, err := OpenJournal(ctx, path, JournalOptions{Now: c.now, Retention: 1 << 62})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	if err := j.Record(ctx, ports.JournalEntry{At: c.t, Tool: "email.send", Decision: ports.DecisionApproved,
		Outcome: ports.OutcomeSuccess, Warnings: []string{"email.sent_copy_failed"}}); err != nil {
		t.Fatal(err)
	}
	got, err := j.Entries(ctx, "", 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v, %v", got, err)
	}
	if got[0].Tool != "email.send" || !reflect.DeepEqual(got[0].Warnings, []string{"email.sent_copy_failed"}) {
		t.Errorf("new entry %+v", got[0])
	}
	if got[1].Tool != "notes.read" || got[1].Warnings != nil || got[1].ArgsDigest != `{"path":"a"}` {
		t.Errorf("old entry %+v", got[1])
	}
}
