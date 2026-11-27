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
		t.Fatalf("entry = %+v\nwant %+v", got[0], want)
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
		t.Fatalf("detail = %s", got[0].Detail)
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
	// Day 12: the entry from day 0 exceeds 10 days; the detail from day 9
	// exceeds 2 days. The purge runs on the next record.
	c.t = start.Add(12 * 24 * time.Hour)
	if err := j.Record(ctx, entry(c.t)); err != nil {
		t.Fatal(err)
	}
	got, _ := j.Entries(ctx, "", 0)
	if len(got) != 3 {
		t.Fatalf("%d entries, want 3 (days 5, 9 and 12)", len(got))
	}
	for _, e := range got {
		hasDetail := len(e.Detail) > 0
		if recent := e.At.Equal(c.t); hasDetail != recent {
			t.Errorf("entry of %v: detail present = %v", e.At.UTC(), hasDetail)
		}
	}

	// On opening too.
	_ = j.Close()
	c.t = start.Add(30 * 24 * time.Hour)
	j2, err := OpenJournal(ctx, path, JournalOptions{Retention: 10 * 24 * time.Hour, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j2.Close() }()
	if got, _ := j2.Entries(ctx, "", 0); len(got) != 0 {
		t.Fatalf("%d entries after reopening, want 0", len(got))
	}
}

// TestJournalWarningsMigration: a journal written before the warnings
// column (ADR 0025) is migrated in place; its rows read back without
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

// TestJournalKeepsFacts: the facts a tool declares are kept outside debug
// mode (ADR 0054).
func TestJournalKeepsFacts(t *testing.T) {
	c := &clock{time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	j, _ := openJournal(t, JournalOptions{Now: c.now})
	ctx := context.Background()
	e := entry(c.t)
	e.Tool, e.Facts = "bash.run", map[string]string{"script": "echo hi", "exit_code": "0"}
	if err := j.Record(ctx, e); err != nil {
		t.Fatal(err)
	}
	got, err := j.Entries(ctx, "", 0)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Facts, e.Facts) {
		t.Fatalf("%+v, %v", got, err)
	}
}

// TestJournalKeepsGrants: the grant a call ran on or saved round-trips,
// constraints included (ADR 0079); an entry without one has none.
func TestJournalKeepsGrants(t *testing.T) {
	c := &clock{time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)}
	j, _ := openJournal(t, JournalOptions{Now: c.now})
	ctx := context.Background()
	grants := []*ports.GrantRecord{
		{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeOnce,
			Constraints: &ports.Constraints{Folders: []string{"/home/me/Projects"}, Outside: ports.LevelConfirm}},
		{Tool: "email.send", Level: ports.LevelConfirm, Scope: ports.ScopeDefaults, EvenContaminated: true,
			Constraints: &ports.Constraints{Accounts: []string{"work"}, Recipients: []string{"@example.com"}, Outside: ports.LevelForbidden}},
		{Tool: "notes.create", Level: ports.LevelAuto, Scope: ports.ScopeSession},
		nil,
	}
	for i, g := range grants {
		e := entry(c.t.Add(time.Duration(i) * time.Second))
		e.Decision, e.Grant = ports.DecisionGranted, g
		if err := j.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := j.Entries(ctx, "", 0)
	if err != nil || len(got) != len(grants) {
		t.Fatalf("%v, %v", got, err)
	}
	for i, g := range grants {
		e := got[len(got)-1-i]
		if e.Decision != ports.DecisionGranted || !reflect.DeepEqual(e.Grant, g) {
			t.Errorf("entry %d: decision %q, grant %+v, expected %+v", i, e.Decision, e.Grant, g)
		}
	}
}

// TestJournalGrantMigration: entries written before the grant column have
// none, and new ones keep theirs.
func TestJournalGrantMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "journal.db")
	old, err := open(ctx, path, journalMigrations[:3])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO journal (at, tool, decision, outcome) VALUES (1, 'notes.create', 'approved', 'success')`); err != nil {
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
	g := &ports.GrantRecord{Tool: "notes.create", Level: ports.LevelAuto, Scope: ports.ScopeSession}
	if err := j.Record(ctx, ports.JournalEntry{At: c.t, Tool: "notes.create", Decision: ports.DecisionGranted,
		Outcome: ports.OutcomeSuccess, Grant: g}); err != nil {
		t.Fatal(err)
	}
	got, err := j.Entries(ctx, "", 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v, %v", got, err)
	}
	if !reflect.DeepEqual(got[0].Grant, g) || got[1].Grant != nil {
		t.Errorf("grants %+v and %+v", got[0].Grant, got[1].Grant)
	}
}

func TestJournalUnreadableGrant(t *testing.T) {
	j, _ := openJournal(t, JournalOptions{})
	ctx := context.Background()
	if _, err := j.db.ExecContext(ctx, `INSERT INTO journal (at, tool, decision, outcome, grant_record) VALUES (1, 'x.y', 'granted', 'success', '{')`); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Entries(ctx, "", 0); err == nil {
		t.Error("an unreadable grant must fail the read")
	}
}
