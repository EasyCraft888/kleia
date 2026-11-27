package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// memCalendar is one account's calendars in memory, for the tools.
type memCalendar struct {
	infos   []calendar.Info
	events  []calendar.Event
	err     error
	created []calendar.Draft
	updated []calendar.Patch
}

func (m *memCalendar) Calendars(context.Context) ([]calendar.Info, error) { return m.infos, m.err }

func (m *memCalendar) Events(_ context.Context, q calendar.Query) ([]calendar.Event, error) {
	if m.err != nil {
		return nil, m.err
	}
	var out []calendar.Event
	for _, e := range m.events {
		if e.SeriesID == "" && e.Recurring {
			continue
		}
		if slices.Contains(q.Calendars, e.Calendar) && e.End.After(q.From) && e.Start.Before(q.To) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *memCalendar) Get(_ context.Context, id calendar.EventID) (calendar.Event, error) {
	for _, e := range m.events {
		if e.ID == id {
			return e, nil
		}
	}
	return calendar.Event{}, calendar.ErrEventNotFound
}

func (m *memCalendar) Create(_ context.Context, _ string, d calendar.Draft) (calendar.EventID, error) {
	m.created = append(m.created, d)
	return "new", nil
}

func (m *memCalendar) Update(_ context.Context, _ calendar.EventID, p calendar.Patch, version string) error {
	if version != "v1" {
		return calendar.ErrEventChanged
	}
	m.updated = append(m.updated, p)
	return nil
}

func (m *memCalendar) Delete(context.Context, calendar.EventID, string) error { return nil }

var paris, _ = time.LoadLocation("Europe/Paris")

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// toolDeps are deps of the accounts given, each a google account of its
// own memCalendar; microsoft accounts have no editor.
func toolDeps(cals map[string]*memCalendar, kinds map[string]string) calendar.Deps {
	accounts := map[string]ports.AccountConfig{}
	for id := range cals {
		kind := kinds[id]
		cfg := `{"mailAccount":"` + id + `","address":"` + id + `@example.test"}`
		if kind == "" {
			kind = calendar.KindGoogle
		} else {
			cfg = `{"mailAccount":"` + id + `","address":"` + id + `@example.test","clientId":"app"}`
		}
		accounts[id] = ports.AccountConfig{Kind: kind, Config: json.RawMessage(cfg)}
	}
	open := func(acc calendar.Account) (calendar.Calendar, error) { return cals[acc.ID], nil }
	return calendar.Deps{
		Settings: func() ports.Settings { return settingsWith(accounts) },
		Open:     map[string]func(calendar.Account) (calendar.Calendar, error){calendar.KindGoogle: open, calendar.KindMicrosoft: open},
		OpenEditor: map[string]func(calendar.Account) (calendar.Editor, error){calendar.KindGoogle: func(acc calendar.Account) (calendar.Editor, error) {
			return cals[acc.ID], nil
		}},
		Now:  func() time.Time { return at("2026-11-30T08:00:00+01:00") },
		Zone: func() *time.Location { return paris },
	}
}

func work() *memCalendar {
	return &memCalendar{
		infos: []calendar.Info{{ID: "main", Name: "Work", Default: true}, {ID: "hol", Name: "Holidays", ReadOnly: true}},
		events: []calendar.Event{
			{ID: "series", Calendar: "main", Title: "Sync", Start: at("2026-11-30T10:00:00+01:00"), End: at("2026-11-30T10:30:00+01:00"), Recurring: true, Version: "v1"},
			{ID: "occ", Calendar: "main", Title: "Sync", Start: at("2026-11-30T10:00:00+01:00"), End: at("2026-11-30T10:30:00+01:00"), Recurring: true, SeriesID: "series", Version: "v1"},
			{ID: "bank", Calendar: "hol", Title: "Bank\u202e holiday\n", Start: at("2026-12-25T00:00:00Z"), End: at("2026-12-26T00:00:00Z"), AllDay: true, Version: "v1"},
		},
	}
}

func handler(t *testing.T, d calendar.Deps, name string) command.Handler {
	t.Helper()
	for _, h := range calendar.Tools(d) {
		if h.Spec().Name == name {
			return h
		}
	}
	t.Fatalf("no tool %s", name)
	return nil
}

func TestToolSpecs(t *testing.T) {
	read := command.Effects{Impact: command.ReadOnly, Output: command.Untrusted, Source: ports.SourceCalendar}
	write := command.Effects{Impact: command.SideEffect, Output: command.Trusted}
	for _, h := range calendar.Tools(calendar.Deps{}) {
		s := h.Spec()
		if _, err := schemaform.Compile(s.Name, s.InputSchema); err != nil {
			t.Errorf("%s: schema: %v", s.Name, err)
		}
		_, prepares := h.(command.Preparer)
		switch s.Name {
		case calendar.ToolList, calendar.ToolSearch, calendar.ToolRead:
			if h.Effects() != read || s.OnceOnly || prepares {
				t.Errorf("%s: %+v", s.Name, s)
			}
		default:
			if h.Effects() != write || !s.OnceOnly || !prepares || s.View != calendar.ViewEvent || !slices.Contains(s.Fixed, "account") {
				t.Errorf("%s: %+v", s.Name, s)
			}
		}
	}
	if len(calendar.DefaultRules) != 3 {
		t.Errorf("rules %+v", calendar.DefaultRules)
	}
	if !slices.Contains(ports.TaintSources(), ports.SourceCalendar) {
		t.Error("calendar is not a taint source")
	}
}

func TestParseTimes(t *testing.T) {
	if b, err := calendar.ParseBound("2026-12-01", paris); err != nil || !b.Equal(at("2026-12-01T00:00:00+01:00")) {
		t.Errorf("date bound %v %v", b, err)
	}
	if b, err := calendar.ParseBound("", paris); err != nil || !b.IsZero() {
		t.Errorf("empty bound %v %v", b, err)
	}
	for _, s := range []string{"2026-12-01T09:00:00", "2026-12-01T09:00:00.5", "tomorrow"} {
		if _, err := calendar.ParseBound(s, paris); !errors.Is(err, calendar.ErrInvalidQuery) {
			t.Errorf("%s: %v", s, err)
		}
	}
	if got := calendar.FormatTime(time.Time{}, false, paris); got != "" {
		t.Errorf("zero %q", got)
	}
}

func TestAgendaRefusesWhatItCannotRead(t *testing.T) {
	ctx := context.Background()
	a := calendar.NewAgenda(calendar.Deps{})
	if _, err := a.Events(ctx, calendar.AgendaQuery{}); !errors.Is(err, calendar.ErrNoAccount) {
		t.Errorf("no account: %v", err)
	}
	if a.Zone() != time.UTC || !a.Now().IsZero() {
		t.Error("defaults")
	}
	a = calendar.NewAgenda(toolDeps(map[string]*memCalendar{"work": work()}, nil))
	for name, q := range map[string]calendar.AgendaQuery{
		"limit":    {Limit: 500},
		"reversed": {From: at("2026-12-02T00:00:00Z"), To: at("2026-12-01T00:00:00Z")},
		"long":     {From: at("2026-01-01T00:00:00Z"), To: at("2026-06-01T00:00:00Z")},
		"calendar": {Calendars: []string{"work"}},
	} {
		if _, err := a.Events(ctx, q); !errors.Is(err, calendar.ErrInvalidQuery) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := a.Events(ctx, calendar.AgendaQuery{Calendars: []string{"home:main"}}); !errors.Is(err, calendar.ErrUnknownAccount) {
		t.Errorf("unknown account: %v", err)
	}
	page, err := a.Events(ctx, calendar.AgendaQuery{Calendars: []string{"work:nope"}})
	if err != nil || len(page.Errors) != 1 || !errors.Is(page.Errors[0].Err, calendar.ErrInvalidQuery) || !page.AllFailed() {
		t.Errorf("unknown calendar: %+v %v", page, err)
	}
	page, err = a.Events(ctx, calendar.AgendaQuery{Calendars: []string{"work:main"}})
	if err != nil || len(page.Events) != 1 || page.Events[0].CalendarName != "Work" || page.Events[0].SeriesRef() != "work:series" || len(page.Calendars) != 1 {
		t.Errorf("one calendar: %+v %v", page, err)
	}
}

func TestAccountErrorCodes(t *testing.T) {
	for err, want := range map[error]errcode.Code{
		calendar.ErrUnreachable:  errcode.CalendarUnreachable,
		context.DeadlineExceeded: errcode.CalendarUnreachable,
		context.Canceled:         errcode.Cancelled,
		errors.New("boom"):       errcode.Internal,
		calendar.ErrNoAccount:    errcode.CalendarNoAccount,
	} {
		if got := (calendar.AccountError{Account: "work", Err: err}).Code(); got.Code != want {
			t.Errorf("%v: %s", err, got.Code)
		}
	}
}

func run(t *testing.T, h command.Handler, args string) (string, error) {
	t.Helper()
	out, err := h.Run(context.Background(), json.RawMessage(args))
	return out.Text, err
}

func prepare(t *testing.T, h command.Handler, args string) (command.Prepared, error) {
	t.Helper()
	return h.(command.Preparer).Prepare(context.Background(), json.RawMessage(args))
}

func TestListingFailsWhenEveryAccountFails(t *testing.T) {
	d := toolDeps(map[string]*memCalendar{"work": {err: calendar.ErrAuthFailed}}, nil)
	_, err := run(t, handler(t, d, calendar.ToolList), `{}`)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CalendarAuthFailed || c.Params["account"] != "work" {
		t.Errorf("err %v", err)
	}
	if _, err := run(t, handler(t, d, calendar.ToolSearch), `{"text": " "}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("blank text: %v", err)
	}
	if _, err := run(t, handler(t, d, calendar.ToolRead), `{"id": "nope"}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("bad ref: %v", err)
	}
}

func TestReadCutsALongDescription(t *testing.T) {
	w := work()
	w.events[1].Description = strings.Repeat("a", calendar.MaxDescriptionChars+1)
	w.events[1].Organizer = calendar.Person{Name: "Bob"}
	w.events[1].Attendees = []calendar.Person{{Address: "a@example.test"}, {Name: "Dana", Address: "d@example.test"}}
	text, err := run(t, handler(t, toolDeps(map[string]*memCalendar{"work": w}, nil), calendar.ToolRead), `{"id": "work:occ"}`)
	if err != nil || !strings.Contains(text, `"truncated":true`) || !strings.Contains(text, `"organizer":"Bob"`) ||
		!strings.Contains(text, `"Dana <d@example.test>"`) || !strings.Contains(text, `"series":"work:series"`) {
		t.Errorf("read %s %v", text, err)
	}
}

func TestWindowCountsCalendarDays(t *testing.T) {
	a := calendar.NewAgenda(toolDeps(map[string]*memCalendar{"work": work()}, nil))
	// Q4 in Paris: 92 calendar days, an hour more across the change of offset.
	from, to := at("2026-10-01T00:00:00+02:00"), at("2027-01-01T00:00:00+01:00")
	if _, _, err := a.Window(from, to); err != nil {
		t.Errorf("Q4: %v", err)
	}
	if _, _, err := a.Window(from, to.Add(time.Minute)); !errors.Is(err, calendar.ErrInvalidQuery) {
		t.Errorf("Q4 and a minute: %v", err)
	}
}

func TestAllDayEventsAreTheWindowsLocalDates(t *testing.T) {
	ctx := context.Background()
	day := func(id, date string) calendar.Event {
		start := at(date + "T00:00:00Z")
		return calendar.Event{ID: calendar.EventID(id), Calendar: "main", Title: id, Start: start, End: start.AddDate(0, 0, 1), AllDay: true, Version: "v1"}
	}
	for zone, want := range map[string][]string{"Europe/Paris": {"d27", "d28"}, "America/New_York": {"d27", "d28"}} {
		loc, _ := time.LoadLocation(zone)
		// An adapter comparing UTC dates to the window's instants returns
		// the day before (east of UTC) or the day after (west of UTC).
		m := &memCalendar{infos: []calendar.Info{{ID: "main", Name: "Work", Default: true}}, events: []calendar.Event{
			day("d26", "2026-11-26"), day("d27", "2026-11-27"), day("d28", "2026-11-28"), day("d29", "2026-11-29"),
		}}
		d := toolDeps(map[string]*memCalendar{"work": m}, nil)
		d.Zone = func() *time.Location { return loc }
		a := calendar.NewAgenda(d)
		from := time.Date(2026, 11, 27, 0, 0, 0, 0, loc)
		page, err := a.Events(ctx, calendar.AgendaQuery{From: from, To: from.AddDate(0, 0, 2)})
		var got []string
		for _, e := range page.Events {
			got = append(got, string(e.ID))
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", zone, got, err)
		}
		// A window ending mid-day keeps the event of that day.
		page, err = a.Events(ctx, calendar.AgendaQuery{From: from, To: from.Add(36 * time.Hour)})
		if err != nil || len(page.Events) != 2 {
			t.Errorf("%s mid-day: %+v %v", zone, page.Events, err)
		}
	}
}

func TestSeriesKeepsItsAllDayFirstDate(t *testing.T) {
	w := work()
	w.events = append(w.events,
		calendar.Event{ID: "days", Calendar: "main", Title: "Holiday", Start: at("2026-12-07T00:00:00Z"), End: at("2026-12-08T00:00:00Z"), AllDay: true, Recurring: true, Version: "v1"},
		calendar.Event{ID: "day2", Calendar: "main", Title: "Holiday", Start: at("2026-12-14T00:00:00Z"), End: at("2026-12-15T00:00:00Z"), AllDay: true, Recurring: true, SeriesID: "days", Version: "v1"},
	)
	up := handler(t, toolDeps(map[string]*memCalendar{"work": w}, nil), calendar.ToolUpdate)
	p, err := prepare(t, up, `{"id": "work:day2", "apply": "series", "patch": {"start": "2026-12-15", "end": "2026-12-17"}}`)
	if err != nil || !strings.Contains(string(p.Args), `"start":"2026-12-07"`) || !strings.Contains(string(p.Args), `"end":"2026-12-09"`) {
		t.Errorf("prepared %+v %v", p, err)
	}
	if _, err := prepare(t, up, `{"id": "work:day2", "apply": "series", "patch": {"start": "2026-12-15T09:00:00Z", "end": "2026-12-15T10:00:00Z"}}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("all-day series to timed: %v", err)
	}
	if _, err := prepare(t, up, `{"id": "work:bank", "apply": "series", "patch": {"start": "2026-12-26", "end": "2026-12-27"}}`); err == nil {
		t.Error("a single event in a read-only calendar is refused")
	}
}

func TestCreate(t *testing.T) {
	w := work()
	d := toolDeps(map[string]*memCalendar{"work": w, "home": {infos: []calendar.Info{{ID: "x", ReadOnly: true}}}}, nil)
	h := handler(t, d, calendar.ToolCreate)
	timed := `"title": "Lunch", "start": "2026-12-01T12:00:00+01:00", "end": "2026-12-01T13:00:00+01:00"`
	if _, err := prepare(t, h, `{`+timed+`}`); !errors.Is(err, calendar.ErrAccountRequired) {
		t.Errorf("several accounts: %v", err)
	}
	p, err := prepare(t, h, `{"calendar": "work:main", `+timed+`}`)
	if err != nil || !strings.Contains(string(p.Args), `"account":"work"`) || p.Details[calendar.DetailCalendar] != "Work" {
		t.Errorf("prepared %+v %v", p, err)
	}
	// A read-only calendar, or none writable, is refused before the approval.
	if _, err := prepare(t, h, `{"calendar": "work:hol", `+timed+`}`); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("prepare read-only calendar: %v", err)
	}
	if _, err := prepare(t, h, `{"account": "home", `+timed+`}`); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("prepare no writable calendar: %v", err)
	}
	if _, err := prepare(t, h, `{"calendar": "work:gone", `+timed+`}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("prepare unknown calendar: %v", err)
	}
	for name, args := range map[string]string{
		"mismatch": `{"account": "home", "calendar": "work:main", ` + timed + `}`,
		"bad ref":  `{"calendar": "main", ` + timed + `}`,
		"allDay":   `{"account": "work", "allDay": true, ` + timed + `}`,
		"timed":    `{"account": "work", "allDay": false, "title": "x", "start": "2026-12-01", "end": "2026-12-02"}`,
		"zone":     `{"account": "work", "timeZone": "Mars/Base", ` + timed + `}`,
		"reversed": `{"account": "work", "title": "x", "start": "2026-12-02", "end": "2026-12-01"}`,
	} {
		if _, err := prepare(t, h, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := run(t, h, `{"account": "work", "calendar": "work:hol", `+timed+`}`); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("read-only calendar: %v", err)
	}
	if _, err := run(t, h, `{"account": "home", `+timed+`}`); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("no writable calendar: %v", err)
	}
	if _, err := run(t, h, `{"account": "work", "calendar": "work:gone", `+timed+`}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("unknown calendar: %v", err)
	}
	text, err := run(t, h, `{"account": "work", "timeZone": "America/New_York", `+timed+`}`)
	if err != nil || text != `{"created":true,"id":"work:new","calendar":"work:main"}` || w.created[0].Zone != "America/New_York" {
		t.Errorf("created %s %v %+v", text, err, w.created)
	}
	ro := toolDeps(map[string]*memCalendar{"shared": work()}, map[string]string{"shared": calendar.KindMicrosoft})
	if _, err := prepare(t, handler(t, ro, calendar.ToolCreate), `{`+timed+`}`); !errors.Is(err, calendar.ErrReadOnly) {
		t.Errorf("kind without editor: %v", err)
	}
}

func TestUpdateAndDelete(t *testing.T) {
	w := work()
	d := toolDeps(map[string]*memCalendar{"work": w}, nil)
	up := handler(t, d, calendar.ToolUpdate)
	del := handler(t, d, calendar.ToolDelete)
	for name, args := range map[string]string{
		"empty patch": `{"id": "work:occ", "apply": "occurrence", "patch": {}}`,
		"start only":  `{"id": "work:occ", "apply": "occurrence", "patch": {"start": "2026-12-01"}}`,
		"zone only":   `{"id": "work:occ", "apply": "occurrence", "patch": {"timeZone": "UTC"}}`,
	} {
		if _, err := prepare(t, up, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, args := range map[string]string{
		"reserved account": `{"id": "work:occ", "apply": "series", "account": "work"}`,
		"reserved version": `{"id": "work:occ", "apply": "series", "version": "v0"}`,
		"series as one":    `{"id": "work:series", "apply": "occurrence"}`,
		"unknown":          `{"id": "work:gone", "apply": "occurrence"}`,
		"bad ref":          `{"id": "gone", "apply": "occurrence"}`,
	} {
		if _, err := prepare(t, del, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p, err := prepare(t, del, `{"id": "work:bank", "apply": "occurrence"}`)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CalendarReadOnly {
		t.Errorf("read-only: %+v %v", p, err)
	}
	p, err = prepare(t, up, `{"id": "work:occ", "apply": "series", "patch": {"title": "Sync 2", "attendees": ["a@example.test"], "start": "2026-12-01T09:00:00Z", "end": "2026-12-01T10:00:00Z"}}`)
	if err != nil || !strings.Contains(string(p.Args), `"id":"work:series"`) || p.Details[calendar.DetailApply] != "series" || p.Details[calendar.DetailRecurring] != "true" {
		t.Fatalf("prepared %+v %v", p, err)
	}
	// The series keeps its first date (2026-11-30): only the time of day
	// and the length apply.
	if !strings.Contains(string(p.Args), `"start":"2026-11-30T10:00:00+01:00"`) || !strings.Contains(string(p.Args), `"end":"2026-11-30T11:00:00+01:00"`) {
		t.Errorf("prepared series timing %s", p.Args)
	}
	if _, err := run(t, up, string(p.Args)); err != nil || len(w.updated) != 1 || *w.updated[0].Zone != "Europe/Paris" ||
		!w.updated[0].Start.Equal(at("2026-11-30T10:00:00+01:00")) || !w.updated[0].End.Equal(at("2026-11-30T11:00:00+01:00")) {
		t.Errorf("updated %v %+v", err, w.updated)
	}
	// Edited in the approval to another date, the series still keeps its first one.
	edited := `{"id": "work:series", "apply": "series", "account": "work", "version": "v1", "patch": {"start": "2027-01-04T08:30:00+01:00", "end": "2027-01-04T09:00:00+01:00"}}`
	if _, err := run(t, up, edited); err != nil || len(w.updated) != 2 || !w.updated[1].Start.Equal(at("2026-11-30T08:30:00+01:00")) || !w.updated[1].End.Equal(at("2026-11-30T09:00:00+01:00")) {
		t.Errorf("edited series %v %+v", err, w.updated)
	}
	if _, err := prepare(t, up, `{"id": "work:occ", "apply": "series", "patch": {"start": "2026-12-01", "end": "2026-12-02"}}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("series to all day: %v", err)
	}
	if _, err := run(t, up, `{"id": "work:series", "apply": "series", "account": "work", "version": "v1", "patch": {"start": "2026-12-01", "end": "2026-12-02"}}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("run series to all day: %v", err)
	}
	if _, err := run(t, up, `{"id": "work:gone", "apply": "series", "account": "work", "version": "v1", "patch": {"start": "2026-12-01T09:00:00Z", "end": "2026-12-01T10:00:00Z"}}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("run unknown series: %v", err)
	}
	// One occurrence moves to the date it is given.
	p, err = prepare(t, up, `{"id": "work:occ", "apply": "occurrence", "patch": {"start": "2026-12-01T09:00:00Z", "end": "2026-12-01T10:00:00Z"}}`)
	if err != nil || !strings.Contains(string(p.Args), `"start":"2026-12-01T09:00:00Z"`) {
		t.Errorf("prepared occurrence %+v %v", p, err)
	}
	if _, err := run(t, up, `{"id": "work:series", "apply": "series", "account": "home", "version": "v1", "patch": {"title": "x"}}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("other account: %v", err)
	}
	if _, err := run(t, up, `{"id": "work:series", "apply": "series", "account": "work", "version": "v0", "patch": {"title": "x"}}`); !errors.Is(err, calendar.ErrEventChanged) {
		t.Errorf("changed: %v", err)
	}
	if text, err := run(t, del, `{"id": "work:occ", "apply": "occurrence", "account": "work", "version": "v1"}`); err != nil || !strings.Contains(text, `"deleted":true`) {
		t.Errorf("deleted %s %v", text, err)
	}
}

func TestDetailsAreCleaned(t *testing.T) {
	w := work()
	w.infos[1].ReadOnly = false
	p, err := prepare(t, handler(t, toolDeps(map[string]*memCalendar{"work": w}, nil), calendar.ToolDelete), `{"id": "work:bank", "apply": "occurrence"}`)
	if err != nil || p.Details[calendar.DetailTitle] != "Bank holiday" || p.Details[calendar.DetailStart] != "2026-12-25" ||
		p.Details[calendar.DetailAllDay] != "true" || p.Details[calendar.DetailCalendar] != "Holidays" {
		t.Errorf("details %+v %v", p.Details, err)
	}
}

func TestReasonsNeverTellTheServer(t *testing.T) {
	err := errors.Join(calendar.ErrUnreachable, errors.New("server said: secret"))
	if got := calendar.Reason(err); got != calendar.ErrUnreachable.Error() {
		t.Errorf("reason %q", got)
	}
	if got := calendar.Reason(errors.New("other")); strings.Contains(got, "other") {
		t.Errorf("reason %q", got)
	}
}
