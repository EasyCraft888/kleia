// Package ical reads iCalendar events (RFC 5545) as calendar events and
// expands their occurrences in a window, for the sources that expand
// locally: CalDAV, .ics files, Calendar.app (ADR 0080, § Recurring
// events). It is built on github.com/emersion/go-ical and
// github.com/teambition/rrule-go.
//
// A file is read whole (Parse); its VEVENTs are grouped by UID into a
// series: the master, and its overrides by RECURRENCE-ID. Expand gives the
// occurrences of a window: RRULE and RDATE generate them, EXDATE removes
// some, an override replaces its occurrence, a CANCELLED one removes it. A
// floating time, or a TZID Go cannot load, is read in the zone the caller
// gives, the user's. An all-day value is a date at midnight UTC, its end
// exclusive, as calendar.Event has it.
//
// An occurrence carries what names it in its source, its UID and
// RECURRENCE-ID (zero for an event that does not recur); its ID, SeriesID,
// Calendar and Version are the adapter's to set.
package ical

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	goical "github.com/emersion/go-ical"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

// maxIterations bounds the occurrences generated for one series in one
// call, so that a dense rule cannot hold a read; the rule's DTSTART is
// first moved close to the window (fastForward).
const maxIterations = 100_000

// Occurrence is one occurrence of an event, or the event itself when it
// does not recur.
type Occurrence struct {
	UID string
	// RecurrenceID is the original start of a recurring event's
	// occurrence; zero for an event that does not recur and for a series.
	RecurrenceID time.Time
	Event        calendar.Event
}

// series is the VEVENTs of one UID.
type series struct {
	uid       string
	master    *goical.Component
	overrides []*goical.Component
}

// File is a parsed iCalendar stream.
type File struct {
	// Calendars are the VCALENDAR objects read, for an adapter that
	// rewrites them (CalDAV).
	Calendars []*goical.Calendar
	zone      *time.Location
	series    map[string]*series
	order     []string
}

// ErrInvalid is a stream that is not iCalendar.
var ErrInvalid = errors.New("ical: not an iCalendar stream")

// Parse reads every VCALENDAR of r; floating times are read in zone (UTC
// when nil). A VEVENT without a UID or a start is left out.
func Parse(r io.Reader, zone *time.Location) (*File, error) {
	if zone == nil {
		zone = time.UTC
	}
	f := &File{zone: zone, series: map[string]*series{}}
	dec := goical.NewDecoder(r)
	for {
		cal, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		f.Calendars = append(f.Calendars, cal)
		for _, child := range cal.Children {
			if child.Name == goical.CompEvent {
				f.add(child)
			}
		}
	}
	return f, nil
}

func (f *File) add(c *goical.Component) {
	uid := text(c, goical.PropUID)
	if uid == "" || c.Props.Get(goical.PropDateTimeStart) == nil {
		return
	}
	s, ok := f.series[uid]
	if !ok {
		s = &series{uid: uid}
		f.series[uid] = s
		f.order = append(f.order, uid)
	}
	if c.Props.Get(goical.PropRecurrenceID) != nil {
		s.overrides = append(s.overrides, c)
		return
	}
	if s.master == nil {
		s.master = c
	}
}

// UIDs are the UIDs of the file, in their order.
func (f *File) UIDs() []string { return append([]string(nil), f.order...) }

// Expand gives the occurrences that end after from and start before to,
// sorted by start.
func (f *File) Expand(from, to time.Time) ([]Occurrence, error) {
	var out []Occurrence
	for _, uid := range f.order {
		out = append(out, f.expand(f.series[uid], from, to)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Event.Start.Before(out[j].Event.Start) })
	return out, nil
}

func overlaps(e calendar.Event, from, to time.Time) bool {
	end := e.End
	if !end.After(e.Start) {
		end = e.Start.Add(time.Nanosecond) // an instant event is in the window of its start
	}
	return e.Start.Before(to) && end.After(from)
}

func (f *File) expand(s *series, from, to time.Time) []Occurrence {
	var out []Occurrence
	replaced := map[int64]bool{}
	for _, o := range s.overrides {
		rid, _, err := readTime(o.Props.Get(goical.PropRecurrenceID), f.zone)
		if err != nil {
			continue
		}
		replaced[rid.Unix()] = true
		if cancelled(o) {
			continue
		}
		e, err := f.event(o)
		if err != nil {
			continue
		}
		e.Recurring = true
		if overlaps(e, from, to) {
			out = append(out, Occurrence{UID: s.uid, RecurrenceID: rid, Event: e})
		}
	}
	if s.master == nil || cancelled(s.master) {
		return out
	}
	master, err := f.event(s.master)
	if err != nil {
		return out // an event that cannot be dated is left out
	}
	set := f.rule(s.master, master)
	if set == nil {
		if overlaps(master, from, to) {
			out = append(out, Occurrence{UID: s.uid, Event: master})
		}
		return out
	}
	length := master.End.Sub(master.Start)
	fastForward(set.GetRRule(), from.Add(-length))
	next := set.Iterator()
	for range maxIterations {
		start, ok := next()
		if !ok || !start.Before(to) {
			break
		}
		if replaced[start.Unix()] {
			continue
		}
		e := master
		e.Start, e.End, e.Recurring = start, start.Add(length), true
		if overlaps(e, from, to) {
			out = append(out, Occurrence{UID: s.uid, RecurrenceID: start, Event: e})
		}
	}
	return out
}

// ErrNotFound is a UID and RECURRENCE-ID no event of the file has.
var ErrNotFound = fmt.Errorf("ical: %w", calendar.ErrEventNotFound)

// Series is the event of a UID as a whole: its master, Recurring when it
// recurs.
func (f *File) Series(uid string) (Occurrence, error) {
	s, ok := f.series[uid]
	if !ok || s.master == nil || cancelled(s.master) {
		return Occurrence{}, ErrNotFound
	}
	e, err := f.event(s.master)
	if err != nil {
		return Occurrence{}, ErrNotFound
	}
	set := f.rule(s.master, e)
	e.Recurring = set != nil || len(s.overrides) > 0
	return Occurrence{UID: uid, Event: e}, nil
}

// Occurrence is one occurrence of a UID: its override, or the master at
// that RECURRENCE-ID when the rule generates it. A zero recurrenceID is the
// event of a UID that does not recur.
func (f *File) Occurrence(uid string, recurrenceID time.Time) (Occurrence, error) {
	s, ok := f.series[uid]
	if !ok {
		return Occurrence{}, ErrNotFound
	}
	if recurrenceID.IsZero() {
		occ, err := f.Series(uid)
		if err != nil || occ.Event.Recurring {
			return Occurrence{}, ErrNotFound
		}
		return occ, nil
	}
	for _, o := range s.overrides {
		rid, _, err := readTime(o.Props.Get(goical.PropRecurrenceID), f.zone)
		if err != nil || !rid.Equal(recurrenceID) {
			continue
		}
		if cancelled(o) {
			return Occurrence{}, ErrNotFound
		}
		e, err := f.event(o)
		if err != nil {
			return Occurrence{}, ErrNotFound
		}
		e.Recurring = true
		return Occurrence{UID: uid, RecurrenceID: rid, Event: e}, nil
	}
	if s.master == nil || cancelled(s.master) {
		return Occurrence{}, ErrNotFound
	}
	master, err := f.event(s.master)
	if err != nil {
		return Occurrence{}, ErrNotFound
	}
	set := f.rule(s.master, master)
	if set == nil {
		return Occurrence{}, ErrNotFound
	}
	length := master.End.Sub(master.Start)
	fastForward(set.GetRRule(), recurrenceID)
	next := set.Iterator()
	for range maxIterations {
		start, ok := next()
		if !ok || start.After(recurrenceID) {
			break
		}
		if start.Equal(recurrenceID) {
			e := master
			e.Start, e.End, e.Recurring = start, start.Add(length), true
			return Occurrence{UID: uid, RecurrenceID: start, Event: e}, nil
		}
	}
	return Occurrence{}, ErrNotFound
}

// FormatRecurrenceID is a RECURRENCE-ID as an adapter keeps it in an
// event's id: a date for an all-day event, UTC otherwise.
func FormatRecurrenceID(t time.Time, allDay bool) string {
	if allDay {
		return t.UTC().Format("20060102")
	}
	return t.UTC().Format("20060102T150405Z")
}

// ParseRecurrenceID reads what FormatRecurrenceID wrote; "" is the zero
// time.
func ParseRecurrenceID(s string) (time.Time, error) {
	switch len(s) {
	case 0:
		return time.Time{}, nil
	case len("20060102"):
		t, err := time.ParseInLocation("20060102", s, time.UTC)
		return t, err //nolint:wrapcheck // a parse error says what failed
	}
	t, err := time.ParseInLocation("20060102T150405Z", s, time.UTC)
	return t, err //nolint:wrapcheck // a parse error says what failed
}

func text(c *goical.Component, name string) string {
	p := c.Props.Get(name)
	if p == nil {
		return ""
	}
	s, err := p.Text()
	if err != nil {
		return p.Value
	}
	return s
}

func cancelled(c *goical.Component) bool {
	return strings.EqualFold(text(c, goical.PropStatus), "CANCELLED")
}

// person reads an ORGANIZER or an ATTENDEE: its CN and its mailto: address.
func person(p goical.Prop) calendar.Person {
	address := p.Value
	if len(address) >= len("mailto:") && strings.EqualFold(address[:len("mailto:")], "mailto:") {
		address = address[len("mailto:"):]
	}
	return calendar.Person{Name: p.Params.Get(goical.ParamCommonName), Address: address}
}
