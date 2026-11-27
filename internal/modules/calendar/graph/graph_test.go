package graph

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/oauth"
)

type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var allowed = static{tok: oauth.Token{Access: "tok", Scopes: Scopes}}

var account = calendar.Account{ID: "work", Kind: calendar.KindMicrosoft, Address: "alice@contoso.test", OAuth: &calendar.OAuthAccount{
	MailAccount: "work", ClientID: "app", Tenant: "common", RefreshToken: "module/calendar/accounts/work/refreshtoken",
}}

type seen struct {
	method, path, query, ifMatch, body string
	prefer                             []string
}

// fakeGraph is Graph on loopback, answering the recorded responses of
// testdata/; "{{base}}" in a file is its own …/v1.0/me.
type fakeGraph struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seen
	status   int
	file     string
}

func newGraph(t *testing.T) *fakeGraph {
	t.Helper()
	f := &fakeGraph{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeGraph) base() string { return f.URL + "/v1.0/me" }

func (f *fakeGraph) opts() []Option {
	return []Option{WithBaseURL(f.base()), WithHTTPClient(f.Client())}
}

func (f *fakeGraph) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, seen{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("If-Match"), string(body), r.Header.Values("Prefer")})
	status, file := f.status, f.file
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	answer := func(status int, name string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if name == "" {
			return
		}
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			panic(err)
		}
		_, _ = w.Write([]byte(strings.ReplaceAll(string(data), "{{base}}", f.base())))
	}
	if status != 0 {
		answer(status, file)
		return
	}
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/v1.0/me")
	switch {
	case r.Method == http.MethodGet && path == "":
		answer(http.StatusOK, "me.json")
	case r.Method == http.MethodGet && path == "/calendars":
		answer(http.StatusOK, "calendars.json")
	case r.Method == http.MethodGet && path == "/calendars/AAMkADcal-default/calendarView":
		if r.URL.Query().Get("$skip") == "100" {
			answer(http.StatusOK, "calendarView_default_2.json")
			return
		}
		answer(http.StatusOK, "calendarView_default.json")
	case r.Method == http.MethodGet && path == "/calendars/AAMkADcal-birthdays/calendarView":
		answer(http.StatusOK, "calendarView_birthdays.json")
	case r.Method == http.MethodGet && path == "/events/AAMkAGseries-weekly":
		answer(http.StatusOK, "event_series.json")
	case r.Method == http.MethodPost && path == "/calendars/AAMkADcal-default/events":
		answer(http.StatusCreated, "event_created.json")
	case r.Method == http.MethodPatch:
		answer(http.StatusOK, "event_created.json")
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	default:
		answer(http.StatusNotFound, "error_404.json")
	}
}

func (f *fakeGraph) last() seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func id(t *testing.T, immutable string) calendar.EventID {
	t.Helper()
	out, err := calendar.EncodeID(idVersion, immutable)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCalendarsTellTheDefaultAndTheReadOnly(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	infos, err := a.Calendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 || infos[0] != (calendar.Info{ID: "AAMkADcal-default", Name: "Calendar", Default: true}) ||
		infos[1] != (calendar.Info{ID: "AAMkADcal-birthdays", Name: "Birthdays", ReadOnly: true}) {
		t.Errorf("calendars %+v", infos)
	}
}

func TestEventsReadTheCalendarViewOfEveryCalendar(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	from := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	events, err := a.Events(context.Background(), calendar.Query{From: from, To: from.AddDate(0, 0, 7)})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, e := range events {
		titles = append(titles, e.Title)
	}
	if got := strings.Join(titles, "|"); got != "Weekly review|Dana's birthday|Offsite|Maybe: conference call|Working from Lyon" {
		t.Fatalf("titles %s", got)
	}
	review := events[0]
	if review.ID != id(t, "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0Av95fJxPQy06okrdICh_SqgAAD-occ-1127") ||
		review.SeriesID != id(t, "AAMkAGseries-weekly") || !review.Recurring || review.Zone != "Europe/Paris" ||
		!review.Start.Equal(time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)) || review.Availability != calendar.AvailabilityBusy ||
		review.Description != "Agenda in the shared notes." || review.Location != "Teams" ||
		review.Organizer.Address != "alice@contoso.test" || len(review.Attendees) != 1 || review.Version == "" ||
		review.Calendar != "AAMkADcal-default" {
		t.Errorf("occurrence %+v", review)
	}
	byTitle := map[string]calendar.Event{}
	for _, e := range events {
		byTitle[e.Title] = e
	}
	off := byTitle["Offsite"]
	if !off.AllDay || off.Availability != calendar.AvailabilityOutOfOffice || off.Zone != "" ||
		off.Description != "Bring your laptop & charger.\nBus at 8:00" || !off.End.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("all-day %+v", off)
	}
	for title, want := range map[string]calendar.Availability{
		"Maybe: conference call": calendar.AvailabilityTentative, "Working from Lyon": calendar.AvailabilityUnknown,
		"Dana's birthday": calendar.AvailabilityFree,
	} {
		if byTitle[title].Availability != want {
			t.Errorf("%s: %s", title, byTitle[title].Availability)
		}
	}
	for _, r := range f.requests {
		if !strings.Contains(strings.Join(r.prefer, ","), `IdType="ImmutableId"`) {
			t.Errorf("no immutable ids: %+v", r)
		}
		if strings.HasSuffix(r.path, "calendarView") && !strings.Contains(r.query, "startDateTime=2026-11-27T00%3A00%3A00Z") {
			t.Errorf("window %s", r.query)
		}
	}
}

func TestEventsMatchTheTextAndStopAtTheLimit(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	from := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	q := calendar.Query{Calendars: []string{"AAMkADcal-default"}, From: from, To: from.AddDate(0, 0, 7), Text: "LAPTOP"}
	events, err := a.Events(context.Background(), q)
	if err != nil || len(events) != 1 || events[0].Title != "Offsite" {
		t.Fatalf("search: %+v, %v", events, err)
	}
	q.Text, q.Limit = "", 1
	f.requests = nil
	events, err = a.Events(context.Background(), q)
	if err != nil || len(events) != 1 || len(f.requests) != 1 {
		t.Fatalf("limit: %+v, %v, %d requests", events, err, len(f.requests))
	}
}

func TestGetReadsTheSeriesWithItsCalendar(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	e, err := a.Get(context.Background(), id(t, "AAMkAGseries-weekly"))
	if err != nil || !e.Recurring || e.SeriesID != "" || e.Calendar != "AAMkADcal-default" || e.Zone != "Europe/Paris" {
		t.Fatalf("series (its Windows zone read as IANA) %+v, %v", e, err)
	}
	if r := f.last(); !strings.Contains(r.query, "$expand=calendar") {
		t.Errorf("query %s", r.query)
	}
	if _, err := a.Get(context.Background(), id(t, "gone")); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := a.Get(context.Background(), "%%%"); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("not an id: %v", err)
	}
}

func TestWritesSendTheEtag(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	paris, _ := time.LoadLocation("Europe/Paris")
	start := time.Date(2026, 12, 1, 12, 30, 0, 0, paris)
	created, err := a.Create(context.Background(), "AAMkADcal-default", calendar.Draft{
		Title: "Lunch with Bob", Start: start, End: start.Add(time.Hour), Zone: "Europe/Paris", Description: "Menu",
		Location: "Bistro", Attendees: []calendar.Person{{Name: "Bob", Address: "bob@contoso.test"}},
	})
	if err != nil || created != id(t, "AAMkAGnew-0001") {
		t.Fatalf("create %q, %v", created, err)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(f.last().body), &body)
	if body["subject"] != "Lunch with Bob" || body["start"].(map[string]any)["dateTime"] != "2026-12-01T12:30:00" ||
		body["start"].(map[string]any)["timeZone"] != "Europe/Paris" || body["isAllDay"] != false {
		t.Errorf("create body %v", body)
	}
	if _, err := a.Create(context.Background(), "", calendar.Draft{}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("no calendar: %v", err)
	}
	title, desc, allDay := "Moved", "New text", true
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	occurrence := id(t, "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0Av95fJxPQy06okrdICh_SqgAAD-occ-1127")
	if err := a.Update(context.Background(), occurrence, calendar.Patch{Title: &title, Description: &desc, Start: &day, AllDay: &allDay}, `W/"v1"`); err != nil {
		t.Fatal(err)
	}
	r := f.last()
	body = nil
	_ = json.Unmarshal([]byte(r.body), &body)
	if r.method != http.MethodPatch || r.ifMatch != `W/"v1"` || body["subject"] != "Moved" || body["isAllDay"] != true ||
		body["start"].(map[string]any)["dateTime"] != "2026-12-02T00:00:00" || !strings.HasSuffix(r.path, "/events/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0Av95fJxPQy06okrdICh_SqgAAD-occ-1127") {
		t.Errorf("update %+v", r)
	}
	if err := a.Delete(context.Background(), id(t, "AAMkAGseries-weekly"), `W/"v2"`); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.method != http.MethodDelete || r.ifMatch != `W/"v2"` || !strings.HasSuffix(r.path, "/events/AAMkAGseries-weekly") {
		t.Errorf("delete %+v", r)
	}
}

func TestFailuresAreClassified(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusPreconditionFailed, "error_412.json", calendar.ErrEventChanged},
		{http.StatusConflict, "error_412.json", calendar.ErrEventChanged},
		{http.StatusForbidden, "error_403_shared_readonly.json", calendar.ErrReadOnly},
		{http.StatusForbidden, "error_403_readonly.json", calendar.ErrReadOnly},
		{http.StatusNotFound, "error_404.json", calendar.ErrEventNotFound},
		{http.StatusTooManyRequests, "", calendar.ErrUnreachable},
	} {
		f := newGraph(t)
		f.status, f.file = c.status, c.file
		a, _ := New(account, allowed, f.opts()...)
		if err := a.Delete(context.Background(), id(t, "x"), `W/"v"`); !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v", c.status, c.file, err)
		}
	}
}

func TestAnAccessDeniedOnAReadIsAMissingScope(t *testing.T) {
	f := newGraph(t)
	f.status, f.file = http.StatusForbidden, "error_403.json"
	a, _ := New(account, allowed, f.opts()...)
	if _, err := a.Get(context.Background(), id(t, "x")); !errors.Is(err, calendar.ErrScopeMissing) {
		t.Errorf("read: %v", err)
	}
}

func TestANextLinkElsewhereIsNotFollowed(t *testing.T) {
	f := newGraph(t)
	a, _ := New(account, allowed, f.opts()...)
	err := each(context.Background(), a.c, "https://evil.test/steal", url.Values{}, func(event) bool { return false })
	if !errors.Is(err, calendar.ErrUnreachable) {
		t.Errorf("a link elsewhere: %v", err)
	}
	if _, err := New(calendar.Account{}, allowed); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no OAuth: %v", err)
	}
	if _, err := New(account, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no tokens: %v", err)
	}
}

func TestAValueInAWindowsZoneIsReadInItsIANAZone(t *testing.T) {
	got, err := dateTimeZone{DateTime: "2026-07-01T09:00:00.0000000", TimeZone: "W. Europe Standard Time"}.in()
	if err != nil || !got.Equal(time.Date(2026, 7, 1, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("%v %v", got, err)
	}
	got, err = dateTimeZone{DateTime: "2026-07-01T09:00:00", TimeZone: "Mars Standard Time"}.in()
	if err != nil || !got.Equal(time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("unknown zone: %v %v", got, err)
	}
}

func TestHTMLText(t *testing.T) {
	got := htmlText(`<div>Hello<br/>world</div><script>alert(1)</script><!-- c --><ul><li>one</li><li>two</li></ul>`)
	if got != "Hello\nworld\n\none\ntwo" {
		t.Errorf("%q", got)
	}
}
