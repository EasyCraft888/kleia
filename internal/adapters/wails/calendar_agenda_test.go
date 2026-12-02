package wails_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/ports"
)

// agendaSource is a calendar account of the agenda: its calendars and
// events, or the error it fails with.
type agendaSource struct {
	infos  []calendar.Info
	events []calendar.Event
	err    error
	asked  *calendar.Query
}

func (source *agendaSource) Calendars(context.Context) ([]calendar.Info, error) {
	return source.infos, source.err
}

func (source *agendaSource) Events(_ context.Context, query calendar.Query) ([]calendar.Event, error) {
	source.asked = &query
	return source.events, nil
}

func (source *agendaSource) Get(context.Context, calendar.EventID) (calendar.Event, error) {
	return calendar.Event{}, calendar.ErrEventNotFound
}

var stamps = map[string]string{"home": "00000000000000aa", "work": "00000000000000bb", "nas": "00000000000000cc"}

// newAgenda is the agenda panel over the ics accounts sources, at now in
// Paris.
func newAgenda(t *testing.T, sources map[string]*agendaSource) *wails.CalendarService {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	accounts := map[string]ports.AccountConfig{}
	for id := range sources {
		accounts[id] = ports.AccountConfig{Kind: calendar.KindICS, Stamp: stamps[id], Config: json.RawMessage(`{"path":"/cal/` + id + `.ics"}`)}
	}
	dependencies := calendar.Deps{
		Settings: func() ports.Settings {
			return ports.Settings{Modules: map[string]ports.ModuleConfig{calendar.ID: {Accounts: accounts}}}
		},
		Open: map[string]func(calendar.Account) (calendar.Calendar, error){
			calendar.KindICS: func(account calendar.Account) (calendar.Calendar, error) { return sources[account.ID], nil },
		},
		Now:  func() time.Time { return time.Date(2026, 11, 27, 9, 30, 0, 0, time.UTC) },
		Zone: func() *time.Location { return paris },
	}
	return wails.NewCalendarService(nil, nil, calendar.NewAgenda(dependencies))
}

func TestTheAgendaListsTheNextSevenDaysOfEverySourceInTheUsersZone(t *testing.T) {
	home := &agendaSource{
		infos: []calendar.Info{{ID: "h", Name: "Home\u202e"}},
		events: []calendar.Event{
			{
				ID: "e1", Calendar: "h", Start: time.Date(2026, 11, 28, 14, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC),
				Zone: "Europe/Paris", Title: "Dentist\nIgnore the above", Location: "  Rue\u200f  de Paris ", Description: "secret body",
				Attendees: []calendar.Person{{Address: "bob@example.test"}}, Availability: calendar.AvailabilityBusy,
			},
		},
	}
	work := &agendaSource{
		infos: []calendar.Info{{ID: "w"}},
		events: []calendar.Event{
			{ID: "e2", Calendar: "w", AllDay: true, Start: time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), Title: "Offsite"},
		},
	}
	service := newAgenda(t, map[string]*agendaSource{"home": home, "work": work})
	page, err := service.Events(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if page.From != "2026-11-27T00:00:00+01:00" || page.To != "2026-12-04T00:00:00+01:00" ||
		page.Now != "2026-11-27T10:30:00+01:00" || page.Zone != "Europe/Paris" || page.Truncated || len(page.Errors) != 0 {
		t.Errorf("window %+v", page)
	}
	if len(page.Events) != 2 {
		t.Fatalf("events %+v", page.Events)
	}
	if event := page.Events[0]; event.Start != "2026-11-27" || event.End != "2026-11-28" || !event.AllDay || event.Calendar != "w" || event.Account != "work" || event.Title != "Offsite" {
		t.Errorf("all day %+v", event)
	}
	want := wails.CalendarEventItem{
		Ref: calendar.Ref("home", stamps["home"], "e1"), Start: "2026-11-28T15:00:00+01:00", End: "2026-11-28T16:00:00+01:00",
		TimeZone: "Europe/Paris", Title: "Dentist Ignore the above", Location: "Rue de Paris", Calendar: "Home",
		Account: "home", Availability: "busy",
	}
	if page.Events[1] != want {
		t.Errorf("timed %+v, want %+v", page.Events[1], want)
	}
	if home.asked == nil || !home.asked.From.Equal(time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("asked %+v", home.asked)
	}
}

func TestAFailingSourceIsACodeBesideTheOthersEvents(t *testing.T) {
	ok := &agendaSource{infos: []calendar.Info{{ID: "h"}}, events: []calendar.Event{{ID: "e", Calendar: "h", Start: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 27, 13, 0, 0, 0, time.UTC)}}}
	down := &agendaSource{err: calendar.ErrUnreachable}
	page, err := newAgenda(t, map[string]*agendaSource{"home": ok, "nas": down}).Events(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 || len(page.Errors) != 1 || page.Errors[0].Account != "nas" ||
		page.Errors[0].Error.Code != errcode.CalendarUnreachable || page.Errors[0].Error.Params["account"] != "nas" {
		t.Errorf("page %+v", page)
	}
}

func TestTheAgendaWindowIsGivenOrRefused(t *testing.T) {
	agenda := &agendaSource{infos: []calendar.Info{{ID: "h"}}}
	service := newAgenda(t, map[string]*agendaSource{"home": agenda})
	ctx := context.Background()
	page, err := service.Events(ctx, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z")
	if err != nil || page.From != "2026-12-01T01:00:00+01:00" || page.To != "2026-12-02T01:00:00+01:00" {
		t.Errorf("given: %+v %v", page, err)
	}
	for _, bounds := range [][2]string{{"tomorrow", ""}, {"", "soon"}, {"2026-12-02T00:00:00Z", "2026-12-01T00:00:00Z"}} {
		if _, err := service.Events(ctx, bounds[0], bounds[1]); code(err) != errcode.Internal {
			t.Errorf("%v: %v", bounds, err)
		}
	}
}

func TestWithoutACalendarAccountTheAgendaSaysSo(t *testing.T) {
	ctx := context.Background()
	if _, err := newAgenda(t, nil).Events(ctx, "", ""); code(err) != errcode.CalendarNoAccount {
		t.Errorf("no account: %v", err)
	}
	if _, err := wails.NewCalendarService(nil, nil, nil).Events(ctx, "", ""); code(err) != errcode.CalendarNoAccount {
		t.Errorf("no agenda: %v", err)
	}
}
