package calapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp/calapptest"
)

const store = "0000AB12"

var ctx = context.Background()

func paris(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no zone database")
	}
	return loc
}

func appleApp() *calapptest.App {
	app := calapptest.New(calendar.KindAppleCalendar)
	app.AddCalendar(calapptest.Calendar{ID: "home", Name: "Home", Writable: true})
	app.AddCalendar(calapptest.Calendar{ID: "holidays", Name: "Holidays"})
	return app
}

func outlookApp() *calapptest.App {
	app := calapptest.New(calendar.KindOutlookClassic)
	app.AddAccount(calapptest.Account{ID: store, Name: "Work", Address: "alice@corp.test"})
	app.AddCalendar(calapptest.Calendar{Account: store, ID: "CA01", Name: "Calendar", Writable: true, Default: true})
	app.AddCalendar(calapptest.Calendar{Account: store, ID: "CA02", Name: "Shared", Writable: false})
	return app
}

func open(t *testing.T, kind string, app calapp.Bridge, zone *time.Location) *calapp.Adapter {
	t.Helper()
	cfg := `{"address":"Calendar"}`
	if kind == calendar.KindOutlookClassic {
		cfg = `{"appAccount":"` + store + `","address":"alice@corp.test"}`
	}
	a, err := calapp.New(calendar.Account{ID: "acc", Kind: kind, Config: json.RawMessage(cfg)}, app, func() *time.Location { return zone })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func titles(events []calendar.Event) string {
	var out []string
	for _, e := range events {
		out = append(out, e.Title+"@"+e.Start.UTC().Format("01-02T15:04"))
	}
	return strings.Join(out, ",")
}

func TestNewRefusesWhatIsNotAnAppAccount(t *testing.T) {
	app := appleApp()
	for _, acc := range []calendar.Account{
		{Kind: calendar.KindGoogle},
		{Kind: calendar.KindOutlookClassic, Config: json.RawMessage(`{"address":"a@b.test"}`)},
		{Kind: calendar.KindAppleCalendar, Config: json.RawMessage(`not json`)},
	} {
		if _, err := calapp.New(acc, app, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
			t.Errorf("%+v: %v", acc, err)
		}
	}
	if _, err := calapp.New(calendar.Account{Kind: calendar.KindAppleCalendar}, nil, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no bridge: %v", err)
	}
	if _, err := calapp.New(calendar.Account{Kind: calendar.KindAppleCalendar}, app, nil); err != nil {
		t.Errorf("no zone: %v", err)
	}
}

func TestCalendarsMarkTheDefault(t *testing.T) {
	cals, err := open(t, calendar.KindAppleCalendar, appleApp(), time.UTC).Calendars(ctx)
	if err != nil || len(cals) != 2 || !cals[0].Default || cals[0].ReadOnly || !cals[1].ReadOnly || cals[1].Default {
		t.Errorf("apple %+v, %v", cals, err)
	}
	cals, err = open(t, calendar.KindOutlookClassic, outlookApp(), time.UTC).Calendars(ctx)
	if err != nil || len(cals) != 2 || !cals[0].Default || !cals[1].ReadOnly {
		t.Errorf("outlook %+v, %v", cals, err)
	}
}

func TestCalendarSeriesAreExpandedInTheUsersZone(t *testing.T) {
	loc := paris(t)
	app := appleApp()
	// Every Monday at 09:00 in Paris, from 2026-10-19: the clocks go back
	// on 2026-10-25, the stand-up stays at 09:00 local.
	first := time.Date(2026, 10, 19, 9, 0, 0, 0, loc)
	app.AddEvent(calapptest.Event{
		Calendar: "home", UID: "standup", Start: first, End: first.Add(15 * time.Minute), Title: "Stand-up",
		RRule: "FREQ=WEEKLY;BYDAY=MO", Excluded: []time.Time{first.AddDate(0, 0, 14)},
	})
	app.AddEvent(calapptest.Event{Calendar: "home", UID: "lunch", Start: time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC), End: time.Date(2026, 10, 27, 13, 0, 0, 0, time.UTC), Title: "Lunch with Bob"})
	app.AddEvent(calapptest.Event{Calendar: "holidays", UID: "day", Start: time.Date(2026, 11, 1, 0, 0, 0, 0, loc), End: time.Date(2026, 11, 2, 0, 0, 0, 0, loc), AllDay: true, Title: "All Saints"})
	a := open(t, calendar.KindAppleCalendar, app, loc)
	got, err := a.Events(ctx, calendar.Query{From: time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Stand-up@10-26T08:00,Lunch with Bob@10-27T12:00,All Saints@11-01T00:00,Stand-up@11-09T08:00"; titles(got) != want {
		t.Errorf("events %s, want %s", titles(got), want)
	}
	occ := got[0]
	if !occ.Recurring || occ.SeriesID == "" || occ.ID == occ.SeriesID || occ.Availability != calendar.AvailabilityUnknown {
		t.Errorf("occurrence %+v", occ)
	}
	if day := got[2]; !day.AllDay || !day.End.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("all-day %+v", day)
	}
	limited, _ := a.Events(ctx, calendar.Query{From: time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Text: "stand-up", Limit: 1})
	if titles(limited) != "Stand-up@10-26T08:00" {
		t.Errorf("text and limit: %s", titles(limited))
	}
	if none, err := a.Events(ctx, calendar.Query{From: first, To: first}); err != nil || len(none) != 0 {
		t.Errorf("an empty window: %v %v", none, err)
	}
	// The occurrence and its series read back by their ids.
	back, err := a.Get(ctx, occ.ID)
	if err != nil || back.ID != occ.ID || !back.Start.Equal(occ.Start) {
		t.Errorf("get occurrence %+v, %v", back, err)
	}
	series, err := calendar.Resolve(ctx, a, occ.ID, calendar.ApplySeries)
	if err != nil || series.ID != occ.SeriesID || !series.Start.Equal(first) || !series.Recurring {
		t.Errorf("series %+v, %v", series, err)
	}
	gone, _ := calendar.EncodeID(1, "home", "standup", "20261102T080000Z") // excluded
	if _, err := a.Get(ctx, gone); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("an excluded occurrence: %v", err)
	}
	for _, id := range []calendar.EventID{"", "x", occ.ID + "x"} {
		if _, err := a.Get(ctx, id); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := a.Events(ctx, calendar.Query{Calendars: []string{"nope"}, From: first, To: first.Add(time.Hour)}); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("an unknown calendar: %v", err)
	}
}

// East of UTC, an all-day occurrence starts at its local midnight in its
// id, the day before at UTC, but reads back at midnight UTC.
func TestAnAllDayOccurrenceReadsBackByItsIDEastOfUTC(t *testing.T) {
	loc := paris(t)
	app := appleApp()
	first := time.Date(2026, 11, 2, 0, 0, 0, 0, loc)
	app.AddEvent(calapptest.Event{
		Calendar: "home", UID: "gym", Start: first, End: first.AddDate(0, 0, 1), AllDay: true,
		Title: "Gym day", RRule: "FREQ=WEEKLY",
	})
	a := open(t, calendar.KindAppleCalendar, app, loc)
	occs, err := a.Events(ctx, calendar.Query{From: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)})
	if err != nil || len(occs) != 1 {
		t.Fatalf("occurrences %s, %v", titles(occs), err)
	}
	back, err := a.Get(ctx, occs[0].ID)
	if err != nil || back.ID != occs[0].ID || !back.AllDay || !back.Start.Equal(time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("get %+v, %v", back, err)
	}
}

func TestAnUnreadableRuleIsASingleEvent(t *testing.T) {
	app := appleApp()
	start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	app.AddEvent(calapptest.Event{Calendar: "home", Start: start, End: start.Add(time.Hour), Title: "Odd", RRule: "FREQ=SOMETIMES"})
	got, err := open(t, calendar.KindAppleCalendar, app, time.UTC).Events(ctx, calendar.Query{From: start.Add(-time.Hour), To: start.Add(48 * time.Hour)})
	if err != nil || titles(got) != "Odd@11-02T09:00" {
		t.Errorf("%s, %v", titles(got), err)
	}
}

func TestCalendarWritesSingleEventsAndSeriesButNoOccurrence(t *testing.T) {
	app := appleApp()
	a := open(t, calendar.KindAppleCalendar, app, time.UTC)
	start := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	id, err := a.Create(ctx, "", calendar.Draft{Title: "Dentist", Start: start, End: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	e, err := a.Get(ctx, id)
	if err != nil || e.Title != "Dentist" || e.Calendar != "home" {
		t.Fatalf("created %+v, %v", e, err)
	}
	title := "Dentist (moved)"
	later := start.Add(2 * time.Hour)
	if err := a.Update(ctx, id, calendar.Patch{Title: &title, Start: &later}, e.Version); err != nil {
		t.Fatal(err)
	}
	moved, _ := a.Get(ctx, id)
	if moved.Title != title || !moved.Start.Equal(later) || !moved.End.Equal(later) {
		t.Errorf("updated %+v", moved)
	}
	if err := a.Update(ctx, id, calendar.Patch{Title: &title}, e.Version); !errors.Is(err, calendar.ErrEventChanged) {
		t.Errorf("a stale version: %v", err)
	}
	if err := a.Delete(ctx, id, moved.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Get(ctx, id); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("deleted: %v", err)
	}
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if _, err := a.Create(ctx, "home", calendar.Draft{Title: "Eve", Start: day, End: day, AllDay: true}); err != nil {
		t.Errorf("all-day: %v", err)
	}

	first := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	app.AddEvent(calapptest.Event{Calendar: "home", UID: "weekly", Start: first, End: first.Add(time.Hour), Title: "Weekly", RRule: "FREQ=WEEKLY"})
	occs, _ := a.Events(ctx, calendar.Query{From: first.AddDate(0, 0, 7), To: first.AddDate(0, 0, 8)})
	if len(occs) != 1 {
		t.Fatalf("occurrences %s", titles(occs))
	}
	if err := a.Update(ctx, occs[0].ID, calendar.Patch{Title: &title}, occs[0].Version); !errors.Is(err, calendar.ErrReadOnly) || !errors.Is(err, calapp.ErrOccurrenceReadOnly) {
		t.Errorf("an occurrence updated: %v", err)
	}
	if err := a.Delete(ctx, occs[0].ID, occs[0].Version); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("an occurrence deleted: %v", err)
	}
	series, _ := calendar.Resolve(ctx, a, occs[0].ID, calendar.ApplySeries)
	if err := a.Update(ctx, series.ID, calendar.Patch{Title: &title}, series.Version); err != nil {
		t.Errorf("the series updated: %v", err)
	}
	if err := a.Delete(ctx, series.ID, ""); err != nil {
		t.Errorf("the series deleted: %v", err)
	}
	if n := len(app.Events()); n != 1 {
		t.Errorf("%d events left", n)
	}
}

func TestWritesTheAppRefuses(t *testing.T) {
	app := appleApp()
	a := open(t, calendar.KindAppleCalendar, app, time.UTC)
	start := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if _, err := a.Create(ctx, "holidays", calendar.Draft{Title: "x", Start: start, End: start}); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("a read-only calendar: %v", err)
	}
	if _, err := a.Create(ctx, "home", calendar.Draft{Title: "x", Start: start, End: start, Attendees: []calendar.Person{{Address: "bob@example.test"}}}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("attendees: %v", err)
	}
	if _, err := a.Create(ctx, "home", calendar.Draft{Title: "x", Start: start, End: start.Add(-time.Hour)}); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("an end before the start: %v", err)
	}
	uid := app.AddEvent(calapptest.Event{Calendar: "holidays", Start: start, End: start.Add(time.Hour), Title: "Holiday"})
	id, _ := calendar.EncodeID(1, "holidays", uid, "")
	title := "y"
	if err := a.Update(ctx, id, calendar.Patch{Title: &title}, ""); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("update in a read-only calendar: %v", err)
	}
	if err := a.Delete(ctx, id, ""); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("delete in a read-only calendar: %v", err)
	}
	people := []calendar.Person{}
	if err := a.Update(ctx, id, calendar.Patch{Attendees: &people}, ""); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("update attendees: %v", err)
	}
	before := start.Add(-time.Hour)
	if err := a.Update(ctx, id, calendar.Patch{Start: &start, End: &before}, ""); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("update an end before its start: %v", err)
	}
	if err := a.Delete(ctx, "nope", ""); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("an id that is not one: %v", err)
	}
	none := calapptest.New(calendar.KindAppleCalendar)
	none.AddCalendar(calapptest.Calendar{ID: "ro", Name: "Subscribed"})
	if _, err := open(t, calendar.KindAppleCalendar, none, time.UTC).Create(ctx, "", calendar.Draft{Start: start, End: start}); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("no writable calendar: %v", err)
	}
}

func TestOutlookExpandsAndWritesOccurrencesAsExceptions(t *testing.T) {
	app := outlookApp()
	a := open(t, calendar.KindOutlookClassic, app, time.UTC)
	first := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	app.AddEvent(calapptest.Event{Calendar: "CA01", UID: "00EE01", Start: first, End: first.Add(30 * time.Minute), Title: "Review", RRule: "FREQ=DAILY;COUNT=5"})
	window := calendar.Query{From: first, To: first.AddDate(0, 0, 7)}
	occs, err := a.Events(ctx, window)
	if err != nil || len(occs) != 5 || occs[1].Availability != calendar.AvailabilityBusy || occs[1].SeriesID == "" {
		t.Fatalf("occurrences %s, %v", titles(occs), err)
	}
	title := "Review (Tuesday)"
	if err := a.Update(ctx, occs[1].ID, calendar.Patch{Title: &title}, occs[1].Version); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(ctx, occs[2].ID, occs[2].Version); err != nil {
		t.Fatal(err)
	}
	occs, _ = a.Events(ctx, window)
	if want := "Review@11-02T09:00,Review (Tuesday)@11-03T09:00,Review@11-05T09:00,Review@11-06T09:00"; titles(occs) != want {
		t.Errorf("after the exceptions %s", titles(occs))
	}
	got, err := a.Get(ctx, occs[1].ID)
	if err != nil || got.Title != title {
		t.Errorf("get the exception %+v, %v", got, err)
	}
	series, err := calendar.Resolve(ctx, a, occs[0].ID, calendar.ApplySeries)
	if err != nil || series.Title != "Review" || !series.Recurring || series.SeriesID != "" {
		t.Errorf("series %+v, %v", series, err)
	}
	all := "Weekly review"
	if err := a.Update(ctx, series.ID, calendar.Patch{Title: &all}, series.Version); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(ctx, series.ID, "stale"); !errors.Is(err, calendar.ErrEventChanged) {
		t.Errorf("a stale series: %v", err)
	}
	id, err := a.Create(ctx, "", calendar.Draft{Title: "1:1", Start: first, End: first.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := a.Get(ctx, id); err != nil || e.Calendar != "CA01" || e.Recurring {
		t.Errorf("created %+v, %v", e, err)
	}
	app.RemoveAccount(store)
	if _, err := a.Events(ctx, window); !errors.Is(err, calendar.ErrAppAccountMissing) {
		t.Errorf("the account gone: %v", err)
	}
}

func TestTheAppsRefusals(t *testing.T) {
	app := outlookApp()
	app.Deny()
	a := open(t, calendar.KindOutlookClassic, app, time.UTC)
	if _, err := a.Calendars(ctx); !errors.Is(err, calendar.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	gone := appleApp()
	gone.Unavailable()
	if _, err := open(t, calendar.KindAppleCalendar, gone, time.UTC).Calendars(ctx); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := open(t, calendar.KindAppleCalendar, appleApp(), time.UTC).Calendars(done); !errors.Is(err, calendar.ErrUnreachable) {
		t.Errorf("no answer: %v", err)
	}
}

func TestConnectListsTheAppsAccounts(t *testing.T) {
	ids, err := calapp.Connect(appleApp(), calendar.KindAppleCalendar)(ctx, calendar.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != calapp.AppleCalendarName || string(ids[0].Config["address"]) != `"Calendar"` {
		t.Errorf("apple %+v, %v", ids, err)
	}
	if _, err := calapp.Connect(calapptest.New(calendar.KindAppleCalendar), calendar.KindAppleCalendar)(ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrAppAccountMissing) {
		t.Errorf("no calendar: %v", err)
	}
	app := outlookApp()
	app.AddAccount(calapptest.Account{ID: "00CD", Name: "No address"})
	app.AddAccount(calapptest.Account{ID: "00EF", Name: "Bad", Address: "Bob <bob@example.test>"})
	ids, err = calapp.Connect(app, calendar.KindOutlookClassic)(ctx, calendar.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != "alice@corp.test" || string(ids[0].Config["appAccount"]) != `"`+store+`"` {
		t.Errorf("outlook %+v, %v", ids, err)
	}
	if _, err := calapp.Connect(calapptest.New(calendar.KindOutlookClassic), calendar.KindOutlookClassic)(ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrAppAccountMissing) {
		t.Errorf("no account: %v", err)
	}
	denied := appleApp()
	denied.Deny()
	if _, err := calapp.Connect(denied, calendar.KindAppleCalendar)(ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	if _, err := calapp.Connect(nil, calendar.KindAppleCalendar)(ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no bridge: %v", err)
	}
	if _, err := calapp.Connect(app, calendar.KindGoogle)(ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("another kind: %v", err)
	}
}

func TestWireRefusesAnAppNotAvailableBeforeAnyScript(t *testing.T) {
	app := appleApp()
	installed := false
	var d calendar.Deps
	calapp.Wire(&d, calendar.KindAppleCalendar, app, func() bool { return installed })
	acc := calendar.Account{Kind: calendar.KindAppleCalendar, Config: json.RawMessage(`{"address":"Calendar"}`)}
	if _, err := d.Open[calendar.KindAppleCalendar](acc); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("open: %v", err)
	}
	if _, err := d.OpenEditor[calendar.KindAppleCalendar](acc); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("open the editor: %v", err)
	}
	if _, err := d.Connect[calendar.KindAppleCalendar](ctx, calendar.ConnectRequest{}); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("connect: %v", err)
	}
	if calendar.KindAvailable(d)(calendar.KindAppleCalendar) || len(app.Runs()) != 0 {
		t.Errorf("offered, or the app was asked: %v", app.Runs())
	}
	installed = true
	cal, err := d.Open[calendar.KindAppleCalendar](acc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cal.Calendars(ctx); err != nil {
		t.Error(err)
	}
	if _, err := d.OpenEditor[calendar.KindAppleCalendar](acc); err != nil {
		t.Error(err)
	}
	if _, err := d.Connect[calendar.KindAppleCalendar](ctx, calendar.ConnectRequest{}); err != nil {
		t.Error(err)
	}
}

func TestDecode(t *testing.T) {
	for code, want := range map[string]error{
		"automation_denied": calendar.ErrAutomationDenied, "app_unavailable": calendar.ErrAppUnavailable,
		"account_missing": calendar.ErrAppAccountMissing, "calendar_missing": calendar.ErrEventNotFound,
		"not_found": calendar.ErrEventNotFound, "changed": calendar.ErrEventChanged,
		"read_only": calendar.ErrReadOnly, "invalid_argument": calendar.ErrInvalidEvent,
	} {
		if err := calapp.Decode([]byte(`{"error":"`+code+`"}`), nil); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if err := calapp.Decode([]byte(`{"error":"failed"}`), nil); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Errorf("failed: %v", err)
	}
	var out map[string]int
	if err := calapp.Decode([]byte(`{"ok":true,"data":{"n":2}}`), &out); err != nil || out["n"] != 2 {
		t.Errorf("data %v, %v", out, err)
	}
}
