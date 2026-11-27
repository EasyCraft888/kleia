// Package calapptest is a fake calendar app for the tests: Calendar or
// classic Outlook, as the calapp scripts see them. It answers each script
// on its JSON contract, from calendars and events held in memory, prints
// its answer as the script does and decodes it with calapp.Decode, and
// records every run with its JSON argument. No app runs, no Apple event
// is sent.
//
// As Calendar does, the apple_calendar fake gives a recurring event as its
// series, never expanded; as Outlook does, the outlook_classic fake
// expands the occurrences of the window, and keeps a change to one of
// them as an exception of its series. Its local time is UTC.
package calapptest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/teambition/rrule-go"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp"
)

// Run is one run of a script: its name and the JSON it was given.
type Run struct {
	Script calapp.Script
	In     json.RawMessage
}

// Account is an account of Outlook's profile.
type Account struct {
	ID, Name, Address string
}

// Calendar is a calendar of the app; Account is the Outlook account that
// holds it (none for Calendar).
type Calendar struct {
	Account, ID, Name string
	Writable, Default bool
}

// Event is an event of the app: a single event, or a series when RRule is
// set.
type Event struct {
	Calendar, UID                string
	Start, End                   time.Time
	AllDay                       bool
	Title, Location, Description string
	Attendees                    []calapp.Person
	RRule                        string
	Excluded                     []time.Time
	// Exceptions are Outlook's changed or deleted occurrences, by the
	// Unix time of their original start.
	Exceptions map[int64]*Exception
	version    int
}

// Exception is one occurrence of an Outlook series changed (its own
// fields) or deleted.
type Exception struct {
	Deleted     bool
	Start, End  time.Time
	Title       string
	version     int
	hasOwnTimes bool
}

// App is the fake app.
type App struct {
	mu          sync.Mutex
	kind        string
	denied      bool
	unavailable bool
	accounts    []Account
	calendars   []Calendar
	events      []*Event
	runs        []Run
	next        int
	versions    int
}

var _ calapp.Bridge = (*App)(nil)

// New returns an app of the kind (calendar.KindAppleCalendar or
// calendar.KindOutlookClassic), empty.
func New(kind string) *App { return &App{kind: kind} }

// AddAccount adds an account to Outlook's profile.
func (a *App) AddAccount(acc Account) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.accounts = append(a.accounts, acc)
}

// RemoveAccount removes the account of that StoreID from Outlook.
func (a *App) RemoveAccount(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.accounts = slices.DeleteFunc(a.accounts, func(acc Account) bool { return acc.ID == id })
}

// AddCalendar adds a calendar.
func (a *App) AddCalendar(c Calendar) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calendars = append(a.calendars, c)
}

// AddEvent adds an event, and returns its uid (one is made when empty).
func (a *App) AddEvent(e Event) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e.UID == "" {
		e.UID = a.uid()
	}
	a.versions++
	e.version = a.versions
	a.events = append(a.events, &e)
	return e.UID
}

// Deny makes the OS (or Outlook's warning) refuse Kleia the control of the
// app; Unavailable makes the app gone.
func (a *App) Deny() { a.set(func() { a.denied = true }) }

// Unavailable makes the app unreachable: not installed, or not starting.
func (a *App) Unavailable() { a.set(func() { a.unavailable = true }) }

// Touch changes an event in the app, as the user does, so that its
// version changes.
func (a *App) Touch(uid string) {
	a.set(func() {
		for _, e := range a.events {
			if e.UID == uid {
				a.versions++
				e.version = a.versions
			}
		}
	})
}

func (a *App) set(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f()
}

// Events are the events the app holds, as they are now.
func (a *App) Events() []Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Event, 0, len(a.events))
	for _, e := range a.events {
		c := *e
		c.Exceptions = map[int64]*Exception{}
		for k, x := range e.Exceptions {
			cx := *x
			c.Exceptions[k] = &cx
		}
		out = append(out, c)
	}
	return out
}

// Runs are the runs so far, in order.
func (a *App) Runs() []Run {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.runs)
}

func (a *App) uid() string {
	a.next++
	if a.kind == calendar.KindOutlookClassic {
		return fmt.Sprintf("00000000E1%06X", a.next)
	}
	return "UID-" + strconv.Itoa(a.next)
}

// failure is a code the script prints.
type failure string

func (f failure) Error() string { return string(f) }

// Run implements calapp.Bridge: in is recorded as JSON, then the script
// answers, as it prints its answer. A context done is the app not
// answering.
func (a *App) Run(ctx context.Context, s calapp.Script, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("calapptest: %w", err)
	}
	a.mu.Lock()
	a.runs = append(a.runs, Run{Script: s, In: raw})
	data, err := a.answer(s, raw)
	a.mu.Unlock()
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", calendar.ErrUnreachable, ctx.Err())
	}
	var printed []byte
	var f failure
	switch {
	case errors.As(err, &f):
		printed, _ = json.Marshal(map[string]string{"error": string(f)})
	case err != nil:
		return err
	default:
		printed, _ = json.Marshal(map[string]any{"ok": true, "data": data})
	}
	return calapp.Decode(printed, out) //nolint:wrapcheck // the bridge's errors
}

// input is the union of what the scripts are given.
type input struct {
	Account    string   `json:"account"`
	Calendars  []string `json:"calendars"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	Calendar   string   `json:"calendar"`
	UID        string   `json:"uid"`
	Occurrence string   `json:"occurrence"`
	Version    string   `json:"version"`
	Set        struct {
		Title       *string `json:"title"`
		Location    *string `json:"location"`
		Description *string `json:"description"`
		Start       *string `json:"start"`
		End         *string `json:"end"`
		AllDay      *bool   `json:"allDay"`
	} `json:"set"`
}

func (a *App) answer(s calapp.Script, raw json.RawMessage) (any, error) {
	if a.unavailable {
		return nil, failure("app_unavailable")
	}
	if a.denied {
		return nil, failure("automation_denied")
	}
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, failure("invalid_argument")
	}
	apple := a.kind == calendar.KindAppleCalendar
	want := map[calapp.Script]bool{
		calapp.AppleCalendars: apple, calapp.AppleEvents: apple, calapp.AppleGet: apple,
		calapp.AppleCreate: apple, calapp.AppleUpdate: apple, calapp.AppleDelete: apple,
		calapp.OutlookAccounts: !apple, calapp.OutlookCalendars: !apple, calapp.OutlookEvents: !apple,
		calapp.OutlookGet: !apple, calapp.OutlookCreate: !apple, calapp.OutlookUpdate: !apple, calapp.OutlookDelete: !apple,
	}
	if !want[s] {
		return nil, fmt.Errorf("calapptest: the script %s is not one of the %s app", s, a.kind)
	}
	if s == calapp.OutlookAccounts {
		return a.accountsOut(), nil
	}
	if !apple && !a.hasAccount(in.Account) {
		return nil, failure("account_missing")
	}
	switch s {
	case calapp.AppleCalendars, calapp.OutlookCalendars:
		return a.calendarsOut(in.Account), nil
	case calapp.AppleEvents, calapp.OutlookEvents:
		return a.eventsOut(in, !apple)
	case calapp.AppleGet, calapp.OutlookGet:
		return a.get(in)
	case calapp.AppleCreate, calapp.OutlookCreate:
		return a.create(in)
	case calapp.AppleUpdate, calapp.OutlookUpdate:
		return a.update(in)
	default: // the delete scripts
		return a.remove(in)
	}
}

func (a *App) hasAccount(id string) bool {
	return slices.ContainsFunc(a.accounts, func(acc Account) bool { return acc.ID == id })
}

func (a *App) accountsOut() any {
	list := []map[string]any{}
	for _, acc := range a.accounts {
		addresses := []string{}
		if acc.Address != "" {
			addresses = append(addresses, acc.Address)
		}
		list = append(list, map[string]any{"id": acc.ID, "name": acc.Name, "addresses": addresses})
	}
	return map[string]any{"accounts": list}
}

func (a *App) calendarsOut(account string) any {
	list := []calapp.Calendar{}
	for _, c := range a.calendars {
		if c.Account == account {
			list = append(list, calapp.Calendar{ID: c.ID, Name: c.Name, Writable: c.Writable, Default: c.Default})
		}
	}
	return map[string]any{"calendars": list}
}

func (a *App) calendar(account, id string) (Calendar, error) {
	for _, c := range a.calendars {
		if c.Account == account && c.ID == id {
			return c, nil
		}
	}
	return Calendar{}, failure("calendar_missing")
}

func (a *App) version(n int) string {
	return calapp.Iso(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Second))
}

// item is an event as the scripts print it.
func (a *App) item(e *Event) calapp.Event {
	excluded := []string{}
	for _, x := range e.Excluded {
		excluded = append(excluded, calapp.Iso(x))
	}
	start, end := calapp.Iso(e.Start), calapp.Iso(e.End)
	return calapp.Event{
		Calendar: e.Calendar, UID: e.UID, Start: start, End: end, AllDay: e.AllDay,
		Title: e.Title, Location: e.Location, Description: e.Description,
		Attendees: slices.Clone(e.Attendees), Recurrence: e.RRule, Excluded: excluded,
		Recurring: e.RRule != "", Version: a.version(e.version), Availability: a.availability(),
	}
}

func (a *App) availability() string {
	if a.kind == calendar.KindAppleCalendar {
		return "unknown"
	}
	return "busy"
}

// occurrence is one occurrence of an Outlook series, its exception
// applied; false when it is deleted.
func (a *App) occurrence(e *Event, original time.Time) (calapp.Event, bool) {
	it := a.item(e)
	it.Recurrence, it.Excluded = "", nil
	it.Occurrence = calapp.Iso(original)
	it.Start, it.End = calapp.Iso(original), calapp.Iso(original.Add(e.End.Sub(e.Start)))
	if x := e.Exceptions[original.Unix()]; x != nil {
		if x.Deleted {
			return calapp.Event{}, false
		}
		if x.hasOwnTimes {
			it.Start, it.End = calapp.Iso(x.Start), calapp.Iso(x.End)
		}
		if x.Title != "" {
			it.Title = x.Title
		}
		it.Version = a.version(x.version)
	}
	return it, true
}

// starts are the original starts of an Outlook series before to.
func starts(e *Event, to time.Time) []time.Time {
	opt, err := rrule.StrToROptionInLocation(e.RRule, time.UTC)
	if err != nil {
		return nil
	}
	opt.Dtstart = e.Start
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil
	}
	var out []time.Time
	next := r.Iterator()
	for range 10_000 {
		s, ok := next()
		if !ok || !s.Before(to) {
			break
		}
		if !slices.ContainsFunc(e.Excluded, func(x time.Time) bool { return x.Equal(s) }) {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) eventsOut(in input, expand bool) (any, error) {
	from, err1 := time.Parse(time.RFC3339Nano, in.From)
	to, err2 := time.Parse(time.RFC3339Nano, in.To)
	if err1 != nil || err2 != nil {
		return nil, failure("invalid_argument")
	}
	for _, id := range in.Calendars {
		if _, err := a.calendar(in.Account, id); err != nil {
			return nil, err
		}
	}
	list := []calapp.Event{}
	for _, e := range a.events {
		if _, err := a.calendar(in.Account, e.Calendar); err != nil {
			continue
		}
		if len(in.Calendars) > 0 && !slices.Contains(in.Calendars, e.Calendar) {
			continue
		}
		switch {
		case e.RRule == "":
			if e.Start.Before(to) && e.End.After(from) {
				list = append(list, a.item(e))
			}
		case !expand:
			if e.Start.Before(to) {
				list = append(list, a.item(e))
			}
		default:
			for _, s := range starts(e, to) {
				it, ok := a.occurrence(e, s)
				st, _ := time.Parse(time.RFC3339Nano, it.Start)
				en, _ := time.Parse(time.RFC3339Nano, it.End)
				if ok && st.Before(to) && en.After(from) {
					list = append(list, it)
				}
			}
		}
	}
	return map[string]any{"events": list}, nil
}

// find is the event an input names, and the original start of the
// occurrence it names (zero for none).
func (a *App) find(in input) (*Event, time.Time, error) {
	if _, err := a.calendar(in.Account, in.Calendar); err != nil {
		return nil, time.Time{}, err
	}
	for _, e := range a.events {
		if e.UID != in.UID || e.Calendar != in.Calendar {
			continue
		}
		if in.Occurrence == "" {
			return e, time.Time{}, nil
		}
		t, err := time.Parse(time.RFC3339Nano, in.Occurrence)
		if err != nil || e.RRule == "" || !slices.ContainsFunc(starts(e, t.Add(time.Second)), t.Equal) {
			return nil, time.Time{}, failure("not_found")
		}
		if x := e.Exceptions[t.Unix()]; x != nil && x.Deleted {
			return nil, time.Time{}, failure("not_found")
		}
		return e, t, nil
	}
	return nil, time.Time{}, failure("not_found")
}

func (a *App) get(in input) (any, error) {
	e, original, err := a.find(in)
	if err != nil {
		return nil, err
	}
	if original.IsZero() {
		it := a.item(e)
		if a.kind == calendar.KindOutlookClassic {
			it.Recurrence, it.Excluded = "", nil
		}
		return map[string]any{"event": it}, nil
	}
	it, _ := a.occurrence(e, original)
	return map[string]any{"event": it}, nil
}

func (a *App) writable(account, id string) error {
	c, err := a.calendar(account, id)
	if err != nil {
		return err
	}
	if !c.Writable {
		return failure("read_only")
	}
	return nil
}

// when reads a start or an end: an instant, or a date of an all-day event.
func when(v *string, allDay bool) (time.Time, error) {
	if v == nil {
		return time.Time{}, failure("invalid_argument")
	}
	layout := time.RFC3339Nano
	if allDay {
		layout = "2006-01-02"
	}
	t, err := time.Parse(layout, *v)
	if err != nil {
		return time.Time{}, failure("invalid_argument")
	}
	return t, nil
}

func (a *App) create(in input) (any, error) {
	if err := a.writable(in.Account, in.Calendar); err != nil {
		return nil, err
	}
	allDay := in.Set.AllDay != nil && *in.Set.AllDay
	start, err := when(in.Set.Start, allDay)
	if err != nil {
		return nil, err
	}
	end, err := when(in.Set.End, allDay)
	if err != nil {
		return nil, err
	}
	e := &Event{Calendar: in.Calendar, UID: a.uid(), Start: start, End: end, AllDay: allDay}
	if in.Set.Title != nil {
		e.Title = *in.Set.Title
	}
	if in.Set.Location != nil {
		e.Location = *in.Set.Location
	}
	if in.Set.Description != nil {
		e.Description = *in.Set.Description
	}
	a.versions++
	e.version = a.versions
	a.events = append(a.events, e)
	return map[string]any{"uid": e.UID}, nil
}

func (a *App) update(in input) (any, error) {
	if err := a.writable(in.Account, in.Calendar); err != nil {
		return nil, err
	}
	e, original, err := a.find(in)
	if err != nil {
		return nil, err
	}
	a.versions++
	if !original.IsZero() {
		if e.Exceptions == nil {
			e.Exceptions = map[int64]*Exception{}
		}
		x := e.Exceptions[original.Unix()]
		if x == nil {
			x = &Exception{version: e.version}
		}
		if in.Version != "" && in.Version != a.version(x.version) {
			return nil, failure("changed")
		}
		if in.Set.Title != nil {
			x.Title = *in.Set.Title
		}
		if in.Set.Start != nil {
			allDay := in.Set.AllDay != nil && *in.Set.AllDay
			if x.Start, err = when(in.Set.Start, allDay); err != nil {
				return nil, err
			}
			if x.End, err = when(in.Set.End, allDay); err != nil {
				return nil, err
			}
			x.hasOwnTimes = true
		}
		x.version = a.versions
		e.Exceptions[original.Unix()] = x
		return map[string]any{}, nil
	}
	if in.Version != "" && in.Version != a.version(e.version) {
		return nil, failure("changed")
	}
	if in.Set.Title != nil {
		e.Title = *in.Set.Title
	}
	if in.Set.Location != nil {
		e.Location = *in.Set.Location
	}
	if in.Set.Description != nil {
		e.Description = *in.Set.Description
	}
	if in.Set.Start != nil {
		allDay := in.Set.AllDay != nil && *in.Set.AllDay
		if e.Start, err = when(in.Set.Start, allDay); err != nil {
			return nil, err
		}
		if e.End, err = when(in.Set.End, allDay); err != nil {
			return nil, err
		}
		e.AllDay = allDay
	}
	e.version = a.versions
	return map[string]any{}, nil
}

func (a *App) remove(in input) (any, error) {
	if err := a.writable(in.Account, in.Calendar); err != nil {
		return nil, err
	}
	e, original, err := a.find(in)
	if err != nil {
		return nil, err
	}
	if !original.IsZero() {
		if x := e.Exceptions[original.Unix()]; in.Version != "" && in.Version != a.version(e.version) && (x == nil || in.Version != a.version(x.version)) {
			return nil, failure("changed")
		}
		if e.Exceptions == nil {
			e.Exceptions = map[int64]*Exception{}
		}
		e.Exceptions[original.Unix()] = &Exception{Deleted: true}
		return map[string]any{}, nil
	}
	if in.Version != "" && in.Version != a.version(e.version) {
		return nil, failure("changed")
	}
	a.events = slices.DeleteFunc(a.events, func(x *Event) bool { return x == e })
	return map[string]any{}, nil
}
