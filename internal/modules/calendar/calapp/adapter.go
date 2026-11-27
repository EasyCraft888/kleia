package calapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/teambition/rrule-go"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/ical"
)

// maxIterations bounds the occurrences generated for one series in one
// call, so that a rule of every minute since 1970 cannot hold a read.
const maxIterations = 100_000

// kind is an app: its scripts, the version byte of its event ids, and how
// it gives recurring events.
type kind struct {
	idVersion                                      byte
	calendars, events, get, create, update, delete Script
	// expands: the app gives a recurring event as its series, expanded
	// here; an occurrence cannot be written alone (Calendar).
	expands bool
	// appAccount: the account names an account of the app (Outlook).
	appAccount bool
}

var kinds = map[string]kind{
	calendar.KindAppleCalendar: {
		idVersion: 1, calendars: AppleCalendars, events: AppleEvents, get: AppleGet,
		create: AppleCreate, update: AppleUpdate, delete: AppleDelete, expands: true,
	},
	calendar.KindOutlookClassic: {
		idVersion: 2, calendars: OutlookCalendars, events: OutlookEvents, get: OutlookGet,
		create: OutlookCreate, update: OutlookUpdate, delete: OutlookDelete, appAccount: true,
	},
}

// ErrOccurrenceReadOnly is a write on one occurrence of a recurring event
// of Calendar, whose scripting dictionary cannot write it alone: the series
// can be written.
var ErrOccurrenceReadOnly = fmt.Errorf("%w: Calendar cannot change one occurrence of a recurring event, only its series", calendar.ErrReadOnly)

// Adapter reads and writes the events of one account of a calendar app.
type Adapter struct {
	b       Bridge
	k       kind
	account string
	zone    func() *time.Location
}

var (
	_ calendar.Calendar         = (*Adapter)(nil)
	_ calendar.Editor           = (*Adapter)(nil)
	_ calendar.OccurrenceWriter = (*Adapter)(nil)
)

// WritesOccurrences implements calendar.OccurrenceWriter: Outlook writes
// one occurrence as an exception of its series, Calendar cannot.
func (a *Adapter) WritesOccurrences() bool { return !a.k.expands }

// New opens the account acc of a calendar app (apple_calendar,
// outlook_classic) through b; zone is the user's time zone, in which
// Calendar's series are expanded and the dates of all-day events read.
func New(acc calendar.Account, b Bridge, zone func() *time.Location) (*Adapter, error) {
	k, ok := kinds[acc.Kind]
	if !ok || b == nil {
		return nil, fmt.Errorf("%w: no calendar app for the kind %q", calendar.ErrInvalidAccount, acc.Kind)
	}
	var cfg calendar.AppAccount
	if len(acc.Config) > 0 {
		if err := json.Unmarshal(acc.Config, &cfg); err != nil {
			return nil, fmt.Errorf("%w: %w", calendar.ErrInvalidAccount, err)
		}
	}
	if k.appAccount && cfg.AppAccount == "" {
		return nil, fmt.Errorf("%w: no account of the app", calendar.ErrInvalidAccount)
	}
	if zone == nil {
		zone = func() *time.Location { return time.UTC }
	}
	return &Adapter{b: b, k: k, account: cfg.AppAccount, zone: zone}, nil
}

// Calendars implements calendar.Calendar. Calendar has no default
// calendar in its dictionary: its first writable one is.
func (a *Adapter) Calendars(ctx context.Context) ([]calendar.Info, error) {
	var out calendarsOut
	if err := a.b.Run(ctx, a.k.calendars, accountIn{Account: a.account}, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	infos := make([]calendar.Info, 0, len(out.Calendars))
	hasDefault := false
	for _, c := range out.Calendars {
		hasDefault = hasDefault || c.Default
		infos = append(infos, calendar.Info{ID: c.ID, Name: c.Name, ReadOnly: !c.Writable, Default: c.Default})
	}
	if !hasDefault {
		for i := range infos {
			if !infos[i].ReadOnly {
				infos[i].Default = true
				break
			}
		}
	}
	return infos, nil
}

// Events implements calendar.Calendar.
func (a *Adapter) Events(ctx context.Context, q calendar.Query) ([]calendar.Event, error) {
	if !q.To.After(q.From) {
		return nil, nil
	}
	var out eventsOut
	in := eventsIn{Account: a.account, Calendars: q.Calendars, From: Iso(q.From), To: Iso(q.To)}
	if in.Calendars == nil {
		in.Calendars = []string{}
	}
	if err := a.b.Run(ctx, a.k.events, in, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	loc := a.zone()
	var list []calendar.Event
	for _, raw := range out.Events {
		occs, err := a.occurrences(raw, loc, q.From, q.To)
		if err != nil {
			continue // an event that cannot be dated is left out
		}
		for _, e := range occs {
			if calendar.MatchText(e, q.Text) {
				list = append(list, e)
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Start.Before(list[j].Start) })
	if q.Limit > 0 && len(list) > q.Limit {
		list = list[:q.Limit]
	}
	return list, nil
}

// Get implements calendar.Calendar.
func (a *Adapter) Get(ctx context.Context, id calendar.EventID) (calendar.Event, error) {
	in, rid, err := a.decode(id)
	if err != nil {
		return calendar.Event{}, err
	}
	var out eventOut
	if err := a.b.Run(ctx, a.k.get, in, &out); err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	raw := out.Event
	raw.Calendar, raw.UID = in.Calendar, in.UID
	loc := a.zone()
	switch {
	case rid.IsZero():
		raw.Occurrence = ""
		return a.event(raw, loc)
	case a.k.expands:
		// The window is wide: an all-day occurrence starts at its local
		// midnight in rid but at midnight UTC once read, a few hours apart;
		// the occurrence is then matched by its id.
		occs, err := a.occurrences(raw, loc, rid.Add(-48*time.Hour), rid.Add(48*time.Hour))
		if err != nil {
			return calendar.Event{}, err
		}
		for _, e := range occs {
			if e.ID == id {
				return e, nil
			}
		}
		return calendar.Event{}, calendar.ErrEventNotFound
	}
	raw.Occurrence, raw.Recurring = Iso(rid), true
	return a.event(raw, loc)
}

// Create implements calendar.Editor: in calendarID, the default calendar
// when empty. The app sends no invitation: attendees are refused.
func (a *Adapter) Create(ctx context.Context, calendarID string, d calendar.Draft) (calendar.EventID, error) {
	if len(d.Attendees) > 0 {
		return "", fmt.Errorf("%w: the calendar app sends no invitation", calendar.ErrInvalidEvent)
	}
	if d.Start.IsZero() || d.End.Before(d.Start) {
		return "", fmt.Errorf("%w: its end is before its start", calendar.ErrInvalidEvent)
	}
	if calendarID == "" {
		cals, err := a.Calendars(ctx)
		if err != nil {
			return "", err
		}
		for _, c := range cals {
			if c.Default {
				calendarID = c.ID
			}
		}
		if calendarID == "" {
			return "", fmt.Errorf("%w: no calendar can be written", calendar.ErrReadOnly)
		}
	}
	title, location, description := d.Title, d.Location, d.Description
	set := fields{Title: &title, Location: &location, Description: &description}
	when(&set, d.Start, d.End, d.AllDay)
	var out createdOut
	if err := a.b.Run(ctx, a.k.create, createIn{Account: a.account, Calendar: calendarID, Set: set}, &out); err != nil {
		return "", err //nolint:wrapcheck // the bridge's errors are the port's
	}
	if out.UID == "" {
		return "", errors.New("calapp: the app gave the new event no id")
	}
	return calendar.EncodeID(a.k.idVersion, calendarID, out.UID, "") //nolint:wrapcheck // the port's errors
}

// Update implements calendar.Editor. Start, End and AllDay change
// together, when Start is set; an End unset is the Start.
func (a *Adapter) Update(ctx context.Context, id calendar.EventID, p calendar.Patch, version string) error {
	in, err := a.target(id)
	if err != nil {
		return err
	}
	if p.Attendees != nil {
		return fmt.Errorf("%w: the calendar app sends no invitation", calendar.ErrInvalidEvent)
	}
	set := fields{Title: p.Title, Location: p.Location, Description: p.Description}
	if p.Start != nil {
		end := *p.Start
		if p.End != nil {
			end = *p.End
		}
		if end.Before(*p.Start) {
			return fmt.Errorf("%w: its end is before its start", calendar.ErrInvalidEvent)
		}
		when(&set, *p.Start, end, p.AllDay != nil && *p.AllDay)
	}
	return a.b.Run(ctx, a.k.update, updateIn{eventIn: in, Version: version, Set: set}, nil) //nolint:wrapcheck // the bridge's errors are the port's
}

// Delete implements calendar.Editor.
func (a *Adapter) Delete(ctx context.Context, id calendar.EventID, version string) error {
	in, err := a.target(id)
	if err != nil {
		return err
	}
	return a.b.Run(ctx, a.k.delete, deleteIn{eventIn: in, Version: version}, nil) //nolint:wrapcheck // the bridge's errors are the port's
}

// when sets the start and the end of set: instants, or the dates of an
// all-day event.
func when(set *fields, start, end time.Time, allDay bool) {
	s, e := Iso(start), Iso(end)
	if allDay {
		s, e = day(start), day(end)
		if e == s {
			e = day(start.AddDate(0, 0, 1))
		}
	}
	set.Start, set.End, set.AllDay = &s, &e, &allDay
}

// decode reads an id of the adapter: what names the event to the script,
// and the original start of an occurrence (zero for a single event or a
// series).
func (a *Adapter) decode(id calendar.EventID) (eventIn, time.Time, error) {
	parts, err := calendar.DecodeID(id, a.k.idVersion, 3)
	if err != nil {
		return eventIn{}, time.Time{}, err //nolint:wrapcheck // the port's errors
	}
	rid, err := ical.ParseRecurrenceID(parts[2])
	if err != nil {
		return eventIn{}, time.Time{}, calendar.ErrEventNotFound
	}
	in := eventIn{Account: a.account, Calendar: parts[0], UID: parts[1]}
	if !rid.IsZero() && !a.k.expands {
		in.Occurrence = Iso(rid)
	}
	return in, rid, nil
}

// target is the event a write names; one occurrence of a series of
// Calendar cannot be written.
func (a *Adapter) target(id calendar.EventID) (eventIn, error) {
	in, rid, err := a.decode(id)
	if err != nil {
		return eventIn{}, err
	}
	if !rid.IsZero() && a.k.expands {
		return eventIn{}, ErrOccurrenceReadOnly
	}
	return in, nil
}

// occurrences are the occurrences of raw in the window: itself, or, for a
// series of an app that does not expand, those its rule generates.
func (a *Adapter) occurrences(raw Event, loc *time.Location, from, to time.Time) ([]calendar.Event, error) {
	if a.k.expands && raw.Recurrence != "" && raw.Occurrence == "" {
		if occs, ok, err := a.expand(raw, loc, from, to); ok || err != nil {
			return occs, err
		}
	}
	e, err := a.event(raw, loc)
	if err != nil {
		return nil, err
	}
	if !overlaps(e, from, to) {
		return nil, nil
	}
	return []calendar.Event{e}, nil
}

// expand generates the occurrences of a series of Calendar in the window,
// in loc, so that they keep their wall-clock time across a change of
// daylight saving time; its excluded dates are left out. ok is false for
// a rule that cannot be read: the event is then read as a single one.
func (a *Adapter) expand(raw Event, loc *time.Location, from, to time.Time) ([]calendar.Event, bool, error) {
	start, err := parseIso(raw.Start)
	if err != nil {
		return nil, false, fmt.Errorf("calapp: %w", err)
	}
	end, err := parseIso(raw.End)
	if err != nil || end.Before(start) {
		end = start
	}
	opt, err := rrule.StrToROptionInLocation(raw.Recurrence, loc)
	if err != nil {
		return nil, false, nil //nolint:nilerr // a rule that cannot be read: the event is read as a single one
	}
	opt.Dtstart = start.In(loc)
	rule, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, false, nil //nolint:nilerr // as above
	}
	excluded := map[int64]bool{}
	for _, x := range raw.Excluded {
		if t, err := parseIso(x); err == nil {
			excluded[t.Unix()] = true
		}
	}
	days := int(end.In(loc).Sub(start.In(loc)).Hours()+12) / 24
	length := end.Sub(start)
	var out []calendar.Event
	next := rule.Iterator()
	for range maxIterations {
		s, more := next()
		if !more || !s.Before(to) {
			break
		}
		if excluded[s.Unix()] {
			continue
		}
		occ := raw
		e := s.Add(length)
		if raw.AllDay {
			e = s.AddDate(0, 0, days)
		}
		occ.Start, occ.End, occ.Occurrence, occ.Recurring = Iso(s), Iso(e), Iso(s), true
		ev, err := a.event(occ, loc)
		if err != nil {
			return nil, true, err
		}
		if overlaps(ev, from, to) {
			out = append(out, ev)
		}
	}
	return out, true, nil
}

// event is the calendar event of what a script printed.
func (a *Adapter) event(raw Event, loc *time.Location) (calendar.Event, error) {
	start, err := parseIso(raw.Start)
	if err != nil {
		return calendar.Event{}, fmt.Errorf("calapp: %w", err)
	}
	end, err := parseIso(raw.End)
	if err != nil || end.Before(start) {
		end = start
	}
	if raw.AllDay {
		start, end = midnight(start, loc), midnight(end, loc)
		if !end.After(start) {
			end = start.AddDate(0, 0, 1)
		}
	}
	availability, ok := availabilities[raw.Availability]
	if !ok {
		availability = calendar.AvailabilityUnknown
	}
	e := calendar.Event{
		Calendar: raw.Calendar, Start: start, End: end, AllDay: raw.AllDay,
		Title: raw.Title, Location: raw.Location, Description: raw.Description,
		Organizer: calendar.Person(raw.Organizer), Version: raw.Version, Availability: availability,
		Recurring: raw.Recurring || raw.Recurrence != "",
	}
	for _, p := range raw.Attendees {
		e.Attendees = append(e.Attendees, calendar.Person(p))
	}
	rid := ""
	if raw.Occurrence != "" {
		t, err := parseIso(raw.Occurrence)
		if err != nil {
			return calendar.Event{}, fmt.Errorf("calapp: %w", err)
		}
		rid = ical.FormatRecurrenceID(t, false)
		e.Recurring = true
		if e.SeriesID, err = calendar.EncodeID(a.k.idVersion, raw.Calendar, raw.UID, ""); err != nil {
			return calendar.Event{}, err //nolint:wrapcheck // the port's errors
		}
	}
	if e.ID, err = calendar.EncodeID(a.k.idVersion, raw.Calendar, raw.UID, rid); err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's errors
	}
	return e, nil
}

// midnight is the date of t in loc, at midnight UTC.
func midnight(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// overlaps tells whether e is in the window: it ends after from and
// starts before to; an instant event is in the window of its start.
func overlaps(e calendar.Event, from, to time.Time) bool {
	end := e.End
	if !end.After(e.Start) {
		end = e.Start.Add(time.Nanosecond)
	}
	return e.Start.Before(to) && end.After(from)
}
