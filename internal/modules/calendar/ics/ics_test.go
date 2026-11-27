package ics_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/ics"
)

func copyFixture(t *testing.T, name, to string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

type world struct {
	allowed, outside string
	protected        []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{allowed: filepath.Join(root, "allowed"), outside: filepath.Join(root, "outside")}
	for _, d := range []string{w.allowed, w.outside, filepath.Join(w.allowed, "cals", "sub")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cals := filepath.Join(w.allowed, "cals")
	copyFixture(t, "team.ics", filepath.Join(cals, "team.ics"))
	copyFixture(t, "holidays.ics", filepath.Join(cals, "holidays.ics"))
	copyFixture(t, "broken.ics", filepath.Join(cals, "broken.ics"))
	copyFixture(t, "holidays.ics", filepath.Join(cals, "sub", "nested.ics"))
	copyFixture(t, "team.ics", filepath.Join(w.outside, "secret.ics"))
	if err := os.WriteFile(filepath.Join(cals, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) guard() (*fsguard.Guard, error) { return fsguard.New([]string{w.allowed}, w.protected) }

func (w *world) adapter(t *testing.T, path string) *ics.Adapter {
	t.Helper()
	cfg, _ := json.Marshal(map[string]string{"path": path})
	a, err := ics.New(calendar.Account{ID: "local", Kind: calendar.KindICS, Config: cfg}, w.guard, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func window(from, to string) calendar.Query {
	f, _ := time.Parse("2006-01-02", from)
	e, _ := time.Parse("2006-01-02", to)
	return calendar.Query{From: f, To: e}
}

func titles(evs []calendar.Event) string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Title)
	}
	return strings.Join(out, ",")
}

func TestFolder(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, filepath.Join(w.allowed, "cals"))
	infos, err := a.Calendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 3 {
		t.Fatalf("calendars %+v", infos)
	}
	names := map[string]string{}
	for _, i := range infos {
		if !i.ReadOnly {
			t.Errorf("writable %+v", i)
		}
		names[i.ID] = i.Name
	}
	if names["team.ics"] != "Team" || names["holidays.ics"] != "holidays" {
		t.Errorf("names %v", names)
	}
	evs, err := a.Events(context.Background(), window("2026-11-30", "2026-12-31"))
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(evs); got != "Team stand-up,Team stand-up (late),Team stand-up,Christmas" {
		t.Fatalf("events %s", got)
	}
	q := window("2026-11-30", "2026-12-31")
	q.Calendars, q.Text, q.Limit = []string{"team.ics"}, "late", 5
	if evs, err := a.Events(context.Background(), q); err != nil || titles(evs) != "Team stand-up (late)" {
		t.Fatalf("filtered %s %v", titles(evs), err)
	}
	q = window("2026-11-30", "2026-12-31")
	q.Limit = 1
	if evs, _ := a.Events(context.Background(), q); len(evs) != 1 {
		t.Fatalf("limit %d", len(evs))
	}
}

func TestGet(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, filepath.Join(w.allowed, "cals", "team.ics"))
	evs, err := a.Events(context.Background(), window("2026-12-01", "2026-12-02"))
	if err != nil || len(evs) != 1 {
		t.Fatalf("%v %v", evs, err)
	}
	e, err := a.Get(context.Background(), evs[0].ID)
	if err != nil || e.Title != "Team stand-up (late)" || e.Calendar != "team.ics" {
		t.Fatalf("occurrence %+v %v", e, err)
	}
	s, err := a.Get(context.Background(), evs[0].SeriesID)
	if err != nil || !s.Recurring || s.Title != "Team stand-up" {
		t.Fatalf("series %+v %v", s, err)
	}
	for _, id := range []calendar.EventID{"bad", mustID(t, "other.ics", "x", ""), mustID(t, "team.ics", "x", ""), mustID(t, "team.ics", "standup@test", "zz")} {
		if _, err := a.Get(context.Background(), id); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func mustID(t *testing.T, parts ...string) calendar.EventID {
	t.Helper()
	id, err := calendar.EncodeID(1, parts...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRereadOnEveryCall(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(w.allowed, "cals", "holidays.ics")
	a := w.adapter(t, path)
	q := window("2026-12-25", "2026-12-26")
	if evs, _ := a.Events(context.Background(), q); titles(evs) != "Christmas" {
		t.Fatalf("before %s", titles(evs))
	}
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(b), "Christmas", "Noël")), 0o600); err != nil {
		t.Fatal(err)
	}
	if evs, _ := a.Events(context.Background(), q); titles(evs) != "Noël" {
		t.Fatalf("after %s", titles(evs))
	}
}

func TestPathNotAllowed(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	outside := filepath.Join(w.outside, "secret.ics")
	a := w.adapter(t, outside)
	if _, err := a.Events(ctx, window("2026-11-30", "2026-12-31")); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("events: %v", err)
	}
	if _, err := a.Calendars(ctx); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("calendars: %v", err)
	}
	if _, err := a.Get(ctx, mustID(t, "secret.ics", "standup@test", "")); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("get: %v", err)
	}
	check := ics.Check(w.guard)
	cfg := func(p string) json.RawMessage { b, _ := json.Marshal(map[string]string{"path": p}); return b }
	if err := check(ctx, calendar.ConnectRequest{Config: cfg(outside)}); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("check outside: %v", err)
	}
	if err := check(ctx, calendar.ConnectRequest{Config: cfg(filepath.Join(w.allowed, "cals"))}); err != nil {
		t.Fatalf("check allowed: %v", err)
	}
	if err := check(ctx, calendar.ConnectRequest{Config: json.RawMessage(`{}`)}); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("check empty: %v", err)
	}
	// A protected zone inside an allowed folder.
	w.protected = []string{filepath.Join(w.allowed, "cals")}
	if err := check(ctx, calendar.ConnectRequest{Config: cfg(filepath.Join(w.allowed, "cals", "team.ics"))}); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("check protected: %v", err)
	}
	w.protected = nil
	// A link out of the allowed folder is left out of a folder.
	if err := os.Symlink(outside, filepath.Join(w.allowed, "cals", "link.ics")); err != nil {
		t.Skip("no symbolic links")
	}
	infos, err := w.adapter(t, filepath.Join(w.allowed, "cals")).Calendars(ctx)
	if err != nil || len(infos) != 3 {
		t.Fatalf("link listed: %+v %v", infos, err)
	}
	// No guard at all.
	cfgNone, _ := json.Marshal(map[string]string{"path": outside})
	none, _ := ics.New(calendar.Account{Config: cfgNone}, nil, nil)
	if _, err := none.Calendars(ctx); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("no guard: %v", err)
	}
	failing, _ := ics.New(calendar.Account{Config: cfgNone}, func() (*fsguard.Guard, error) { return nil, errors.New("boom") }, nil)
	if _, err := failing.Calendars(ctx); !errors.Is(err, calendar.ErrPathNotAllowed) {
		t.Fatalf("failing guard: %v", err)
	}
}

func TestMissingAndInvalid(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, filepath.Join(w.allowed, "gone.ics"))
	if _, err := a.Events(context.Background(), window("2026-11-30", "2026-12-31")); !errors.Is(err, calendar.ErrUnreachable) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := ics.New(calendar.Account{Config: json.RawMessage(`{"path":""}`)}, w.guard, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("empty path: %v", err)
	}
	broken := w.adapter(t, filepath.Join(w.allowed, "cals", "broken.ics"))
	if evs, err := broken.Events(context.Background(), window("2026-11-30", "2026-12-31")); err != nil || len(evs) != 0 {
		t.Fatalf("broken: %v %v", evs, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.adapter(t, filepath.Join(w.allowed, "cals")).Events(ctx, window("2026-11-30", "2026-12-31")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}
