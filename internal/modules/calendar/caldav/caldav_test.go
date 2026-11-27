package caldav_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/caldav"
	"github.com/easycraft/kleia/internal/modules/calendar/caldav/caldavtest"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type secrets map[ports.SecretRef]string

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", ports.ErrSecretNotFound
	}
	return v, nil
}

func password(p string) secrets {
	return secrets{module.AccountSecretRef(calendar.ID, "dav", caldav.SecretPassword): p}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type world struct {
	srv  *caldavtest.Server
	work string
	a    *caldav.Adapter
}

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

func account(t *testing.T, url, cal string) calendar.Account {
	t.Helper()
	cfg, err := json.Marshal(map[string]string{"url": url, "username": "alice", "calendar": cal})
	if err != nil {
		t.Fatal(err)
	}
	return calendar.Account{ID: "dav", Kind: calendar.KindCalDAV, Config: cfg}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	srv := caldavtest.New("alice", "s3cret")
	t.Cleanup(srv.Close)
	w := &world{srv: srv}
	w.work = srv.AddCalendar("work", "Work", false)
	srv.AddCalendar("holidays", "Holidays", true)
	srv.Put(w.work+"standup.ics", fixture(t, "standup.ics"))
	srv.Put(w.work+"lunch.ics", fixture(t, "lunch.ics"))
	w.a = w.adapter(t, srv.URL, "s3cret")
	return w
}

func (w *world) adapter(t *testing.T, url, pass string) *caldav.Adapter {
	t.Helper()
	a, err := caldav.New(account(t, url, w.work), password(pass), w.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (w *world) opts() []caldav.Option {
	return []caldav.Option{
		caldav.WithHTTPClient(w.srv.Client()), caldav.WithLookup(nil),
		caldav.WithZone(time.UTC), caldav.WithNow(func() time.Time { return now }),
	}
}

func window(from, to string) calendar.Query {
	f, _ := time.Parse("2006-01-02", from)
	e, _ := time.Parse("2006-01-02", to)
	return calendar.Query{From: f, To: e}
}

func titles(evs []calendar.Event) string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Title+"@"+e.Start.UTC().Format("01-02T15:04"))
	}
	return strings.Join(out, ",")
}

func TestCalendars(t *testing.T) {
	w := newWorld(t)
	infos, err := w.a.Calendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 {
		t.Fatalf("calendars %+v", infos)
	}
	for _, i := range infos {
		switch i.Name {
		case "Work":
			if !i.Default || i.ReadOnly {
				t.Errorf("work %+v", i)
			}
		case "Holidays":
			if i.Default || !i.ReadOnly {
				t.Errorf("holidays %+v", i)
			}
		default:
			t.Errorf("unexpected %+v", i)
		}
	}
}

func TestEventsExpandsLocally(t *testing.T) {
	w := newWorld(t)
	q := window("2026-11-30", "2026-12-02")
	evs, err := w.a.Events(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := titles(evs), "Team stand-up@11-30T08:00,Team stand-up@12-01T08:00,Lunch with Bob@12-01T12:00"; got != want {
		t.Fatalf("events %s, want %s", got, want)
	}
	if !evs[0].Recurring || evs[0].SeriesID == "" || evs[0].Version == "" || evs[0].Calendar != w.work {
		t.Errorf("occurrence %+v", evs[0])
	}
	q.Text, q.Limit = "bob", 1
	evs, err = w.a.Events(context.Background(), q)
	if err != nil || titles(evs) != "Lunch with Bob@12-01T12:00" {
		t.Fatalf("search %s %v", titles(evs), err)
	}
	q = window("2026-11-30", "2026-12-02")
	q.Calendars = []string{caldavtest.Home + "holidays/"}
	if evs, err := w.a.Events(context.Background(), q); err != nil || len(evs) != 0 {
		t.Fatalf("holidays %v %v", evs, err)
	}
}

func TestGet(t *testing.T) {
	w := newWorld(t)
	evs, err := w.a.Events(context.Background(), window("2026-12-01", "2026-12-02"))
	if err != nil {
		t.Fatal(err)
	}
	occ, err := w.a.Get(context.Background(), evs[0].ID)
	if err != nil || !occ.Start.Equal(evs[0].Start) || occ.Title != "Team stand-up" {
		t.Fatalf("occurrence %+v %v", occ, err)
	}
	series, err := w.a.Get(context.Background(), evs[0].SeriesID)
	if err != nil || !series.Recurring || series.SeriesID != "" || series.Zone != "Europe/Paris" {
		t.Fatalf("series %+v %v", series, err)
	}
	if _, err := w.a.Get(context.Background(), "nope"); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("bad id: %v", err)
	}
	other, _ := calendar.EncodeID(1, "https://evil.test/x.ics", "u", "")
	if _, err := w.a.Get(context.Background(), other); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("absolute href: %v", err)
	}
	missing, _ := calendar.EncodeID(1, w.work+"missing.ics", "u", "")
	if _, err := w.a.Get(context.Background(), missing); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	id, err := w.a.Create(ctx, "", calendar.Draft{
		Title: "Review", Location: "Office", Start: start, End: start.Add(time.Hour),
		Attendees: []calendar.Person{{Name: "Bob", Address: "bob@example.test"}, {Name: "nobody"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reqs := w.srv.Requests()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodPut || last.IfNoneMatch != "*" {
		t.Errorf("create sent %+v", last)
	}
	e, err := w.a.Get(ctx, id)
	if err != nil || e.Title != "Review" || len(e.Attendees) != 1 || !e.Start.Equal(start) {
		t.Fatalf("created %+v %v", e, err)
	}
	title := "Review (moved)"
	moved := start.Add(2 * time.Hour)
	if err := w.a.Update(ctx, id, calendar.Patch{Title: &title, Start: &moved}, e.Version); err != nil {
		t.Fatal(err)
	}
	e2, err := w.a.Get(ctx, id)
	if err != nil || e2.Title != title || !e2.Start.Equal(moved) || !e2.End.Equal(moved.Add(time.Hour)) {
		t.Fatalf("updated %+v %v", e2, err)
	}
	if err := w.a.Update(ctx, id, calendar.Patch{Title: &title}, e.Version); !errors.Is(err, calendar.ErrEventChanged) {
		t.Fatalf("stale update: %v", err)
	}
	if err := w.a.Delete(ctx, id, e.Version); !errors.Is(err, calendar.ErrEventChanged) {
		t.Fatalf("stale delete: %v", err)
	}
	if err := w.a.Delete(ctx, id, e2.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := w.a.Get(ctx, id); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	if _, err := w.a.Create(ctx, caldavtest.Home+"holidays/", calendar.Draft{Start: start, End: start.Add(time.Hour)}); !errors.Is(err, calendar.ErrReadOnly) {
		t.Fatalf("read-only create: %v", err)
	}
	if _, err := w.a.Create(ctx, "/elsewhere/", calendar.Draft{Start: start, End: start.Add(time.Hour)}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Fatalf("unknown calendar: %v", err)
	}
	if _, err := w.a.Create(ctx, "", calendar.Draft{Start: start, End: start}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Fatalf("empty event: %v", err)
	}
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	allDay, err := w.a.Create(ctx, w.work, calendar.Draft{Title: "Off", AllDay: true, Start: day, End: day.AddDate(0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := w.a.Get(ctx, allDay); err != nil || !e.AllDay || !e.Start.Equal(day) {
		t.Fatalf("all-day %+v %v", e, err)
	}
}

func TestOccurrenceAndSeriesWrites(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	evs, err := w.a.Events(ctx, window("2026-12-01", "2026-12-02"))
	if err != nil {
		t.Fatal(err)
	}
	occ := evs[0]
	title := "Stand-up (Bob leads)"
	if err := w.a.Update(ctx, occ.ID, calendar.Patch{Title: &title}, occ.Version); err != nil {
		t.Fatal(err)
	}
	raw, _ := w.srv.Object(w.work + "standup.ics")
	if !strings.Contains(raw, "RECURRENCE-ID;TZID=Europe/Paris:20261201T090000") {
		t.Fatalf("no override:\n%s", raw)
	}
	got, err := w.a.Events(ctx, window("2026-11-30", "2026-12-03"))
	if err != nil {
		t.Fatal(err)
	}
	if s := titles(got); !strings.Contains(s, "Stand-up (Bob leads)@12-01T08:00") || !strings.Contains(s, "Team stand-up@12-02T08:00") {
		t.Fatalf("after override: %s", s)
	}
	// The override is written again in place.
	o2, err := w.a.Get(ctx, occ.ID)
	if err != nil {
		t.Fatal(err)
	}
	loc := "Room 2"
	if err := w.a.Update(ctx, occ.ID, calendar.Patch{Location: &loc}, o2.Version); err != nil {
		t.Fatal(err)
	}
	raw, _ = w.srv.Object(w.work + "standup.ics")
	if strings.Count(raw, "RECURRENCE-ID") != 1 {
		t.Fatalf("override duplicated:\n%s", raw)
	}
	// Deleting an occurrence: EXDATE on the master, override removed.
	o3, _ := w.a.Get(ctx, occ.ID)
	if err := w.a.Delete(ctx, occ.ID, o3.Version); err != nil {
		t.Fatal(err)
	}
	raw, _ = w.srv.Object(w.work + "standup.ics")
	if !strings.Contains(raw, "EXDATE;TZID=Europe/Paris:20261201T090000") || strings.Contains(raw, "RECURRENCE-ID") {
		t.Fatalf("occurrence not excluded:\n%s", raw)
	}
	got, _ = w.a.Events(ctx, window("2026-11-30", "2026-12-03"))
	if s := titles(got); strings.Contains(s, "12-01T08:00") {
		t.Fatalf("deleted occurrence listed: %s", s)
	}
	if _, err := w.a.Get(ctx, occ.ID); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("deleted occurrence read: %v", err)
	}
	// The series is a rewrite of the master.
	series, err := w.a.Get(ctx, occ.SeriesID)
	if err != nil {
		t.Fatal(err)
	}
	all := "All hands"
	if err := w.a.Update(ctx, occ.SeriesID, calendar.Patch{Title: &all}, series.Version); err != nil {
		t.Fatal(err)
	}
	got, _ = w.a.Events(ctx, window("2026-11-30", "2026-12-05"))
	for _, e := range got {
		if e.Recurring && e.Title != all {
			t.Fatalf("series not rewritten: %s", titles(got))
		}
	}
	raw, _ = w.srv.Object(w.work + "standup.ics")
	if !strings.Contains(raw, "SEQUENCE:") || !strings.Contains(raw, "RRULE:FREQ=DAILY;COUNT=5") {
		t.Fatalf("master:\n%s", raw)
	}
	series, _ = w.a.Get(ctx, occ.SeriesID)
	if err := w.a.Delete(ctx, occ.SeriesID, series.Version); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.srv.Object(w.work + "standup.ics"); ok {
		t.Fatal("series not deleted")
	}
}

func TestOccurrenceNotGenerated(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	evs, _ := w.a.Events(ctx, window("2026-12-01", "2026-12-02"))
	parts, err := calendar.DecodeID(evs[0].ID, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := calendar.EncodeID(1, parts[0], parts[1], "20261201T083000Z")
	title := "x"
	if err := w.a.Update(ctx, bad, calendar.Patch{Title: &title}, evs[0].Version); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("update: %v", err)
	}
	if err := w.a.Delete(ctx, bad, evs[0].Version); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Fatalf("delete: %v", err)
	}
}

func TestTLSRequired(t *testing.T) {
	w := newWorld(t)
	if _, err := caldav.New(account(t, "http://"+strings.TrimPrefix(w.srv.URL, "https://"), w.work), password("s3cret")); !errors.Is(err, calendar.ErrTLSRequired) {
		t.Fatalf("http: %v", err)
	}
	r := calendar.ConnectRequest{AccountID: "dav", Config: account(t, "http://cal.example.test", "").Config}
	if err := caldav.Check(context.Background(), r); !errors.Is(err, calendar.ErrTLSRequired) {
		t.Fatalf("check: %v", err)
	}
	if _, err := caldav.Connect(w.opts()...)(context.Background(), r); !errors.Is(err, calendar.ErrTLSRequired) {
		t.Fatalf("connect: %v", err)
	}
	r.Config = json.RawMessage(`{"url":"https://"}`)
	if err := caldav.Check(context.Background(), r); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("no host: %v", err)
	}
	r.Config = json.RawMessage(`{`)
	if err := caldav.Check(context.Background(), r); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("bad json: %v", err)
	}
	// A redirection to http:// is never followed.
	w.srv.Redirects["/"] = "http://" + strings.TrimPrefix(w.srv.URL, "https://") + "/"
	a := w.adapter(t, w.srv.URL, "s3cret")
	if _, err := a.Calendars(context.Background()); !errors.Is(err, calendar.ErrTLSRequired) {
		t.Fatalf("redirect: %v", err)
	}
}

func TestAuthAndTransportErrors(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, w.srv.URL, "wrong")
	if _, err := a.Calendars(context.Background()); !errors.Is(err, calendar.ErrAuthFailed) {
		t.Fatalf("wrong password: %v", err)
	}
	noPassword, err := caldav.New(account(t, w.srv.URL, w.work), secrets{}, w.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noPassword.Events(context.Background(), window("2026-11-30", "2026-12-01")); !errors.Is(err, calendar.ErrAuthFailed) {
		t.Fatalf("no password: %v", err)
	}
	// The default client does not trust the test certificate.
	untrusted, err := caldav.New(account(t, w.srv.URL, w.work), password("s3cret"), caldav.WithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrusted.Calendars(context.Background()); !errors.Is(err, calendar.ErrTLS) {
		t.Fatalf("untrusted: %v", err)
	}
	closed := caldavtest.New("alice", "s3cret")
	closed.Close()
	gone := w.adapter(t, closed.URL, "s3cret")
	if _, err := gone.Calendars(context.Background()); !errors.Is(err, calendar.ErrUnreachable) {
		t.Fatalf("closed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.adapter(t, w.srv.URL, "s3cret").Calendars(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestDiscovery(t *testing.T) {
	w := newWorld(t)
	// A path of the server that is no principal: the well-known URI.
	a := w.adapter(t, w.srv.URL+"/somewhere/", "s3cret")
	if infos, err := a.Calendars(context.Background()); err != nil || len(infos) != 2 {
		t.Fatalf("well-known: %v %v", infos, err)
	}
	// A server with no CalDAV there: the SRV record's context URL.
	plain := caldavtest.New("alice", "s3cret")
	t.Cleanup(plain.Close)
	plain.Redirects["/.well-known/caldav"] = "/nothing/here/at/all/"
	plain.Redirects["/somewhere/"] = "/nothing/here/at/all/"
	looked := ""
	opts := append(w.opts(), caldav.WithHTTPClient(w.srv.Client()), caldav.WithLookup(func(_ context.Context, domain string) (string, error) {
		looked = domain
		return w.srv.URL + "/", nil
	}))
	srv, err := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), opts...)
	if err != nil {
		t.Fatal(err)
	}
	if infos, err := srv.Calendars(context.Background()); err != nil || len(infos) != 2 || looked == "" {
		t.Fatalf("srv: %v %v %q", infos, err, looked)
	}
	// An SRV record to http:// is refused.
	opts = append(w.opts(), caldav.WithLookup(func(context.Context, string) (string, error) { return "http://cal.example.test/", nil }))
	insecure, _ := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), opts...)
	if _, err := insecure.Calendars(context.Background()); !errors.Is(err, calendar.ErrTLSRequired) {
		t.Fatalf("srv http: %v", err)
	}
	// Nothing found.
	none, _ := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), w.opts()...)
	if _, err := none.Calendars(context.Background()); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("nothing: %v", err)
	}
}

func TestConnect(t *testing.T) {
	w := newWorld(t)
	r := calendar.ConnectRequest{
		AccountID: "dav", Kind: calendar.KindCalDAV,
		Config:  json.RawMessage(`{"url":"` + w.srv.URL + `","username":"alice"}`),
		Secrets: password("s3cret"),
	}
	ids, err := caldav.Connect(w.opts()...)(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Address != "Work" || string(ids[0].Config["calendar"]) != `"`+w.work+`"` {
		t.Fatalf("identities %+v", ids)
	}
	r.Secrets = password("wrong")
	if _, err := caldav.Connect(w.opts()...)(context.Background(), r); !errors.Is(err, calendar.ErrAuthFailed) {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestReadOnlyCalendarWrite(t *testing.T) {
	w := newWorld(t)
	hol := caldavtest.Home + "holidays/"
	w.srv.Put(hol+"xmas.ics", strings.ReplaceAll(fixture(t, "lunch.ics"), "lunch@test", "xmas@test"))
	id, _ := calendar.EncodeID(1, hol+"xmas.ics", "xmas@test", "")
	title := "x"
	if err := w.a.Update(context.Background(), id, calendar.Patch{Title: &title}, ""); !errors.Is(err, calendar.ErrReadOnly) {
		t.Fatalf("update read-only: %v", err)
	}
}

// Moving a series moves its overrides' RECURRENCE-IDs and its EXDATEs
// with it: no occurrence appears twice, a deleted one stays deleted.
func TestMovingASeriesKeepsItsExceptions(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	evs, err := w.a.Events(ctx, calendar.Query{From: window("2026-12-01", "").From, To: window("2026-12-03", "").From, Text: "Team stand-up"})
	if err != nil || len(evs) != 2 {
		t.Fatalf("%s, %v", titles(evs), err)
	}
	title := "Stand-up (Bob leads)"
	if err := w.a.Update(ctx, evs[0].ID, calendar.Patch{Title: &title}, evs[0].Version); err != nil {
		t.Fatal(err)
	}
	second, _ := w.a.Get(ctx, evs[1].ID)
	if err := w.a.Delete(ctx, evs[1].ID, second.Version); err != nil {
		t.Fatal(err)
	}
	series, err := w.a.Get(ctx, evs[0].SeriesID)
	if err != nil {
		t.Fatal(err)
	}
	later := series.Start.Add(time.Hour)
	if err := w.a.Update(ctx, series.ID, calendar.Patch{Start: &later}, series.Version); err != nil {
		t.Fatal(err)
	}
	q := window("2026-11-30", "2026-12-06")
	q.Text = "stand-up"
	got, err := w.a.Events(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	want := "Team stand-up@11-30T09:00,Stand-up (Bob leads)@12-01T08:00,Team stand-up@12-03T09:00,Team stand-up@12-04T09:00"
	if titles(got) != want {
		raw, _ := w.srv.Object(w.work + "standup.ics")
		t.Fatalf("events %s, want %s\n%s", titles(got), want, raw)
	}
}

// An all-day series moved by whole days moves its EXDATEs by as many.
func TestMovingAnAllDaySeriesShiftsItsDates(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.srv.Put(w.work+"gym.ics", "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:gym@test\nDTSTAMP:20261101T000000Z\n"+
		"DTSTART;VALUE=DATE:20261130\nDTEND;VALUE=DATE:20261201\nRRULE:FREQ=DAILY;COUNT=4\nEXDATE;VALUE=DATE:20261201\nSUMMARY:Gym\nEND:VEVENT\nEND:VCALENDAR\n")
	id, _ := calendar.EncodeID(1, w.work+"gym.ics", "gym@test", "")
	series, err := w.a.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	next, allDay := series.Start.AddDate(0, 0, 1), true
	if err := w.a.Update(ctx, id, calendar.Patch{Start: &next, AllDay: &allDay}, series.Version); err != nil {
		t.Fatal(err)
	}
	got, _ := w.a.Events(ctx, window("2026-11-29", "2026-12-06"))
	var gym []string
	for _, e := range got {
		if e.Title == "Gym" {
			gym = append(gym, e.Start.Format("01-02"))
		}
	}
	if strings.Join(gym, ",") != "12-01,12-03,12-04" {
		raw, _ := w.srv.Object(w.work + "gym.ics")
		t.Fatalf("gym %v\n%s", gym, raw)
	}
}

// The discovery sends the password only to the host typed or one of its
// subdomains: an SRV record or a redirection to another host is the
// discovery code, nothing sent there; a redirection the rule allows is
// followed to the host it leads to.
func TestDiscoveryStaysOnTheHostTyped(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	plain := caldavtest.New("alice", "s3cret")
	t.Cleanup(plain.Close)
	plain.Redirects["/somewhere/"] = "/nothing/here/at/all/"
	elsewhere := strings.Replace(w.srv.URL, "127.0.0.1", "localhost", 1)

	// An SRV record naming another host.
	opts := append(w.opts(), caldav.WithLookup(func(context.Context, string) (string, error) { return elsewhere + "/", nil }))
	plain.Redirects["/.well-known/caldav"] = "/nothing/here/at/all/"
	before := len(w.srv.Requests())
	srv, _ := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), opts...)
	_, err := srv.Calendars(ctx)
	if !errors.Is(err, calendar.ErrDiscoveryFailed) {
		t.Fatalf("srv to another host: %v", err)
	}
	if c := calendar.ErrorCode("dav", err); c == nil || c.Code != errcode.CalendarDiscoveryFailed {
		t.Fatalf("code %v", c)
	}
	if n := len(w.srv.Requests()); n != before {
		t.Fatalf("the other host received %d requests", n-before)
	}

	// A redirection of the well-known URI to another host.
	plain.Redirects["/.well-known/caldav"] = elsewhere + "/"
	moved, _ := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), w.opts()...)
	if _, err := moved.Calendars(ctx); !errors.Is(err, calendar.ErrDiscoveryFailed) || errors.Is(err, calendar.ErrAuthFailed) {
		t.Fatalf("redirect to another host: %v", err)
	}
	if n := len(w.srv.Requests()); n != before {
		t.Fatalf("the other host received %d requests", n-before)
	}

	// A redirection to the same host, another port: followed, and the
	// calendars are read there.
	plain.Redirects["/.well-known/caldav"] = w.srv.URL + "/"
	same, _ := caldav.New(account(t, plain.URL+"/somewhere/", w.work), password("s3cret"), w.opts()...)
	if infos, err := same.Calendars(ctx); err != nil || len(infos) != 2 {
		t.Fatalf("redirect on the same host: %v %v", infos, err)
	}
	if evs, err := same.Events(ctx, window("2026-12-01", "2026-12-02")); err != nil || len(evs) == 0 {
		t.Fatalf("events after the redirect: %v %v", evs, err)
	}
}

// An id names a resource of a discovered calendar only: a forged href
// outside them, or one that climbs out of a calendar, is not found, and
// nothing is asked of the server for it.
func TestForgedHrefsAreNotFound(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.srv.Put(caldavtest.Principal+"secret.ics", strings.ReplaceAll(fixture(t, "lunch.ics"), "lunch@test", "secret@test"))
	if _, err := w.a.Calendars(ctx); err != nil {
		t.Fatal(err)
	}
	title := "x"
	for _, href := range []string{
		caldavtest.Principal + "secret.ics",
		w.work + "../../secret.ics",
		w.work + "%2e%2e/%2e%2e/secret.ics",
		w.work + "./lunch.ics",
	} {
		id, _ := calendar.EncodeID(1, href, "secret@test", "")
		before := len(w.srv.Requests())
		if _, err := w.a.Get(ctx, id); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("get %s: %v", href, err)
		}
		if err := w.a.Update(ctx, id, calendar.Patch{Title: &title}, ""); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("update %s: %v", href, err)
		}
		if err := w.a.Delete(ctx, id, ""); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("delete %s: %v", href, err)
		}
		if n := len(w.srv.Requests()); n != before {
			t.Errorf("%s: %d requests sent", href, n-before)
		}
	}
	if _, ok := w.srv.Object(caldavtest.Principal + "secret.ics"); !ok {
		t.Fatal("the resource outside the calendars was deleted")
	}
}

// A server that answers weak ETags (W/"…") is read, and written with the
// strong form of the ETag.
func TestWeakETags(t *testing.T) {
	w := newWorld(t)
	w.srv.WeakETags = true
	ctx := context.Background()
	evs, err := w.a.Events(ctx, window("2026-12-01", "2026-12-02"))
	if err != nil || len(evs) == 0 {
		t.Fatalf("%v %v", evs, err)
	}
	e, err := w.a.Get(ctx, evs[0].ID)
	if err != nil || strings.HasPrefix(e.Version, "W/") {
		t.Fatalf("get %+v, %v", e, err)
	}
	title := "Stand-up (weak)"
	if err := w.a.Update(ctx, evs[0].ID, calendar.Patch{Title: &title}, e.Version); err != nil {
		t.Fatalf("update: %v", err)
	}
	start := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	if _, err := w.a.Create(ctx, "", calendar.Draft{Title: "Review", Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatalf("create: %v", err)
	}
}
