package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/oauth"
)

// static hands out one access token.
type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var allowed = static{tok: oauth.Token{Access: "tok", Scopes: Scopes}}

var account = calendar.Account{ID: "perso", Kind: calendar.KindGoogle, Address: "alice@gmail.test", OAuth: &calendar.OAuthAccount{
	MailAccount: "perso", RefreshToken: "module/calendar/accounts/perso/refreshtoken",
}}

// seen is a request the fake API received.
type seen struct {
	method, path, query, ifMatch, body string
}

// fakeAPI is the Calendar API on loopback, answering the recorded
// responses of testdata/.
type fakeAPI struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seen
	// status forces the answer of a write: a status and a recorded error.
	status int
	file   string
}

func newAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeAPI) opts() []Option {
	return []Option{WithBaseURL(f.URL + "/calendar/v3"), WithHTTPClient(f.Client())}
}

func recorded(name string) []byte {
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		panic(err)
	}
	return data
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, seen{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("If-Match"), string(body)})
	status, file := f.status, f.file
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	answer := func(status int, name string) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(status)
		if name != "" {
			_, _ = w.Write(recorded(name))
		}
	}
	if status != 0 {
		answer(status, file)
		return
	}
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/calendar/v3/")
	switch {
	case r.Method == http.MethodGet && path == "users/me/calendarList":
		answer(http.StatusOK, "calendarList.json")
	case r.Method == http.MethodGet && path == "users/me/calendarList/primary":
		answer(http.StatusOK, "calendarList_primary.json")
	case r.Method == http.MethodGet && path == "calendars/alice@gmail.test/events":
		if r.URL.Query().Get("pageToken") == "page-2" {
			answer(http.StatusOK, "events_primary_2.json")
			return
		}
		answer(http.StatusOK, "events_primary.json")
	case r.Method == http.MethodGet && path == "calendars/family0123456789@group.calendar.google.com/events":
		answer(http.StatusOK, "events_family.json")
	case r.Method == http.MethodGet && strings.HasPrefix(path, "calendars/fr.french%23holiday"):
		_, _ = w.Write([]byte(`{"items": []}`))
	case r.Method == http.MethodGet && path == "calendars/alice@gmail.test/events/standup123":
		answer(http.StatusOK, "event_series.json")
	case r.Method == http.MethodGet && path == "calendars/alice@gmail.test/events/gone":
		answer(http.StatusNotFound, "error_404.json")
	case r.Method == http.MethodPost && path == "calendars/alice@gmail.test/events":
		answer(http.StatusOK, "event_created.json")
	case r.Method == http.MethodPatch, r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	default:
		answer(http.StatusNotFound, "error_404.json")
	}
}

func (f *fakeAPI) last() seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func id(t *testing.T, cal, ev string) calendar.EventID {
	t.Helper()
	out, err := calendar.EncodeID(idVersion, cal, ev)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCalendarsTellTheDefaultAndTheReadOnly(t *testing.T) {
	f := newAPI(t)
	a, err := New(account, allowed, f.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := a.Calendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []calendar.Info{
		{ID: "alice@gmail.test", Name: "alice@gmail.test", Default: true},
		{ID: "family0123456789@group.calendar.google.com", Name: "Home"},
		{ID: "fr.french#holiday@group.v.calendar.google.com", Name: "Holidays in France", ReadOnly: true},
	}
	if len(infos) != len(want) {
		t.Fatalf("calendars %+v", infos)
	}
	for i := range want {
		if infos[i] != want[i] {
			t.Errorf("calendar %d: %+v, want %+v", i, infos[i], want[i])
		}
	}
}

func TestEventsExpandAndMapEveryCalendar(t *testing.T) {
	f := newAPI(t)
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
	if got := strings.Join(titles, "|"); got != "Team stand-up|Dentist|Grandma's birthday|A type from the future|Out of office" {
		t.Fatalf("titles %s", got)
	}
	standup := events[0]
	if !standup.Recurring || standup.SeriesID != id(t, "alice@gmail.test", "standup123") ||
		standup.ID != id(t, "alice@gmail.test", "standup123_20261127T090000Z") {
		t.Errorf("occurrence %+v", standup)
	}
	if !standup.Start.Equal(time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)) || standup.Zone != "Europe/Paris" ||
		standup.Version != `"3461234567890000"` || standup.Availability != calendar.AvailabilityBusy ||
		standup.Organizer != (calendar.Person{Name: "Alice", Address: "alice@gmail.test"}) || len(standup.Attendees) != 2 ||
		standup.Location != "Room 4" || standup.Description != "Daily sync" || standup.Calendar != "alice@gmail.test" {
		t.Errorf("stand-up %+v", standup)
	}
	byTitle := map[string]calendar.Event{}
	for _, e := range events {
		byTitle[e.Title] = e
	}
	if byTitle["Dentist"].Availability != calendar.AvailabilityTentative {
		t.Errorf("dentist %s", byTitle["Dentist"].Availability)
	}
	if byTitle["Out of office"].Availability != calendar.AvailabilityOutOfOffice {
		t.Errorf("ooo %s", byTitle["Out of office"].Availability)
	}
	if byTitle["A type from the future"].Availability != calendar.AvailabilityUnknown {
		t.Errorf("unknown type %s", byTitle["A type from the future"].Availability)
	}
	b := byTitle["Grandma's birthday"]
	if !b.AllDay || b.Availability != calendar.AvailabilityFree ||
		!b.Start.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)) || !b.End.Equal(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("all-day %+v", b)
	}
	// Every request expanded the occurrences server-side, in the window.
	for _, r := range f.requests {
		if strings.HasSuffix(r.path, "/events") && (!strings.Contains(r.query, "singleEvents=true") || !strings.Contains(r.query, "timeMin=2026-11-27T00%3A00%3A00Z")) {
			t.Errorf("request %+v", r)
		}
	}
}

func TestEventsMatchTheTextAndStopAtTheLimit(t *testing.T) {
	f := newAPI(t)
	a, _ := New(account, allowed, f.opts()...)
	from := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	events, err := a.Events(context.Background(), calendar.Query{Calendars: []string{"alice@gmail.test"}, From: from, To: from.AddDate(0, 0, 7), Text: "stand-u"})
	if err != nil || len(events) != 1 || events[0].Title != "Team stand-up" {
		t.Fatalf("search: %+v, %v", events, err)
	}
	if strings.Contains(f.requests[0].query, "q=") {
		t.Errorf("a server-side text, which matches whole words only: %s", f.requests[0].query)
	}
	events, err = a.Events(context.Background(), calendar.Query{Calendars: []string{"alice@gmail.test"}, From: from, To: from.AddDate(0, 0, 7), Limit: 1})
	if err != nil || len(events) != 1 {
		t.Fatalf("limit: %+v, %v", events, err)
	}
}

func TestGetReadsASeriesAndAStaleIDIsNotFound(t *testing.T) {
	f := newAPI(t)
	a, _ := New(account, allowed, f.opts()...)
	e, err := a.Get(context.Background(), id(t, "alice@gmail.test", "standup123"))
	if err != nil || !e.Recurring || e.SeriesID != "" || e.Title != "Team stand-up" {
		t.Fatalf("series %+v, %v", e, err)
	}
	if _, err := a.Get(context.Background(), id(t, "alice@gmail.test", "gone")); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("gone: %v", err)
	}
	for _, bad := range []calendar.EventID{"not-base64!", "", calendar.EventID(strings.Repeat("A", 600))} {
		if _, err := a.Get(context.Background(), bad); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	other, _ := calendar.EncodeID(2, "alice@gmail.test", "x")
	if _, err := a.Get(context.Background(), other); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("another version: %v", err)
	}
}

func TestResolveGivesTheSeriesOfAnOccurrence(t *testing.T) {
	f := newAPI(t)
	a, _ := New(account, allowed, f.opts()...)
	series := id(t, "alice@gmail.test", "standup123")
	got, err := calendar.Resolve(context.Background(), a, series, calendar.ApplySeries)
	if err != nil || got.ID != series {
		t.Fatalf("series: %+v, %v", got, err)
	}
}

func TestCreateUpdateDeleteSendTheEtagAndNotify(t *testing.T) {
	f := newAPI(t)
	a, _ := New(account, allowed, f.opts()...)
	paris, _ := time.LoadLocation("Europe/Paris")
	start := time.Date(2026, 12, 1, 12, 30, 0, 0, paris)
	created, err := a.Create(context.Background(), "alice@gmail.test", calendar.Draft{
		Title: "Lunch with Bob", Start: start, End: start.Add(time.Hour), Zone: "Europe/Paris",
		Location: "Bistro", Description: "Menu", Attendees: []calendar.Person{{Name: "Bob", Address: "bob@example.test"}},
	})
	if err != nil || created != id(t, "alice@gmail.test", "new0001") {
		t.Fatalf("create: %q, %v", created, err)
	}
	r := f.last()
	var body map[string]any
	_ = json.Unmarshal([]byte(r.body), &body)
	if r.method != http.MethodPost || !strings.Contains(r.query, "sendUpdates=all") || body["summary"] != "Lunch with Bob" ||
		body["start"].(map[string]any)["dateTime"] != "2026-12-01T12:30:00+01:00" || body["location"] != "Bistro" {
		t.Errorf("create request %+v", r)
	}
	if _, err := a.Create(context.Background(), "", calendar.Draft{}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("no calendar: %v", err)
	}
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	title, allDay := "Moved", true
	occurrence := id(t, "alice@gmail.test", "standup123_20261127T090000Z")
	if err := a.Update(context.Background(), occurrence, calendar.Patch{Title: &title, Start: &day, AllDay: &allDay}, `"v1"`); err != nil {
		t.Fatal(err)
	}
	r = f.last()
	body = nil
	_ = json.Unmarshal([]byte(r.body), &body)
	if r.method != http.MethodPatch || r.path != "/calendar/v3/calendars/alice@gmail.test/events/standup123_20261127T090000Z" ||
		r.ifMatch != `"v1"` || body["summary"] != "Moved" || body["start"].(map[string]any)["date"] != "2026-12-02" {
		t.Errorf("update request %+v", r)
	}
	series := id(t, "alice@gmail.test", "standup123")
	if err := a.Delete(context.Background(), series, `"v2"`); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.method != http.MethodDelete || r.ifMatch != `"v2"` || !strings.HasSuffix(r.path, "/events/standup123") {
		t.Errorf("delete request %+v", r)
	}
}

func TestWriteFailuresAreClassified(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusPreconditionFailed, "error_412.json", calendar.ErrEventChanged},
		{http.StatusForbidden, "error_403_scope.json", calendar.ErrScopeMissing},
		{http.StatusForbidden, "error_403_forbidden.json", calendar.ErrReadOnly},
		{http.StatusNotFound, "error_404.json", calendar.ErrEventNotFound},
		{http.StatusServiceUnavailable, "", calendar.ErrUnreachable},
		{http.StatusBadRequest, "", calendar.ErrInvalidEvent},
	} {
		f := newAPI(t)
		f.status, f.file = c.status, c.file
		a, _ := New(account, allowed, f.opts()...)
		if err := a.Delete(context.Background(), id(t, "alice@gmail.test", "x"), `"v"`); !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v", c.status, c.file, err)
		}
	}
	f := newAPI(t)
	a, _ := New(account, static{tok: oauth.Token{Access: "expired"}}, f.opts()...)
	if _, err := a.Calendars(context.Background()); !errors.Is(err, calendar.ErrAuthFailed) {
		t.Errorf("refused token: %v", err)
	}
	a, _ = New(account, static{err: oauth.ErrAuthFailed}, f.opts()...)
	if _, err := a.Calendars(context.Background()); !errors.Is(err, calendar.ErrAuthFailed) {
		t.Errorf("refused refresh: %v", err)
	}
	f.Close()
	a, _ = New(account, allowed, f.opts()...)
	if _, err := a.Calendars(context.Background()); !errors.Is(err, calendar.ErrUnreachable) {
		t.Errorf("closed: %v", err)
	}
}

func TestNewRefusesAnAccountWithoutTokens(t *testing.T) {
	if _, err := New(calendar.Account{}, allowed); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no OAuth: %v", err)
	}
	if _, err := New(account, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no tokens: %v", err)
	}
}
