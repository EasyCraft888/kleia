package ical

import (
	"fmt"
	"strings"
	"time"

	goical "github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

// Layouts of an iCalendar value.
const (
	dateLayout     = "20060102"
	localLayout    = "20060102T150405"
	utcLayout      = "20060102T150405Z"
	errNoStartText = "no DTSTART"
)

// LoadZone is the zone of a TZID: an IANA name, or one with a vendor
// prefix ("/mozilla.org/20050126_1/Europe/Paris"); false for one Go does
// not know (a Windows name, a custom VTIMEZONE).
func LoadZone(tzid string) (*time.Location, bool) {
	tzid = strings.Trim(strings.TrimSpace(tzid), `"`)
	if tzid == "" {
		return nil, false
	}
	parts := strings.Split(strings.Trim(tzid, "/"), "/")
	for i := range parts {
		if loc, err := time.LoadLocation(strings.Join(parts[i:], "/")); err == nil && loc != time.Local {
			return loc, true
		}
	}
	return nil, false
}

// readTime reads a date or a date-time: a date at midnight UTC (all-day),
// a UTC time, a time of its TZID, or a floating one in zone. A value list
// gives its first value.
func readTime(p *goical.Prop, zone *time.Location) (time.Time, bool, error) {
	if p == nil {
		return time.Time{}, false, fmt.Errorf("ical: %s", errNoStartText)
	}
	return readValue(p, strings.TrimSpace(strings.Split(p.Value, ",")[0]), zone)
}

// readValue reads one value of p.
func readValue(p *goical.Prop, value string, zone *time.Location) (time.Time, bool, error) {
	if p.ValueType() == goical.ValueDate || len(value) == len(dateLayout) {
		t, err := time.ParseInLocation(dateLayout, value, time.UTC)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("ical: date %q: %w", value, err)
		}
		return t, true, nil
	}
	if strings.HasSuffix(value, "Z") {
		t, err := time.ParseInLocation(utcLayout, value, time.UTC)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("ical: time %q: %w", value, err)
		}
		return t, false, nil
	}
	loc := zone
	if l, ok := LoadZone(p.Params.Get(goical.PropTimezoneID)); ok {
		loc = l
	}
	t, err := time.ParseInLocation(localLayout, value, loc)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("ical: time %q: %w", value, err)
	}
	return t, false, nil
}

// values reads every value of every prop of name (EXDATE, RDATE): a
// PERIOD or an unreadable value is left out.
func values(c *goical.Component, name string, zone *time.Location) []time.Time {
	var out []time.Time
	for i := range c.Props[name] {
		p := &c.Props[name][i]
		if p.ValueType() == goical.ValuePeriod {
			continue
		}
		for _, v := range strings.Split(p.Value, ",") {
			if t, _, err := readValue(p, strings.TrimSpace(v), zone); err == nil {
				out = append(out, t)
			}
		}
	}
	return out
}

// zoneName is the IANA zone of a start: its TZID when Go knows it, UTC for
// a UTC time, the user's for a floating one; none for a date.
func zoneName(p *goical.Prop, t time.Time, allDay bool) string {
	if allDay {
		return ""
	}
	if l, ok := LoadZone(p.Params.Get(goical.PropTimezoneID)); ok {
		return l.String()
	}
	return t.Location().String()
}

// event is the calendar event of a VEVENT.
func (f *File) event(c *goical.Component) (calendar.Event, error) {
	startProp := c.Props.Get(goical.PropDateTimeStart)
	start, allDay, err := readTime(startProp, f.zone)
	if err != nil {
		return calendar.Event{}, err
	}
	end := start
	if p := c.Props.Get(goical.PropDateTimeEnd); p != nil {
		if t, _, err := readTime(p, f.zone); err == nil && !t.Before(start) {
			end = t
		}
	} else if p := c.Props.Get(goical.PropDuration); p != nil {
		if d, err := p.Duration(); err == nil && d > 0 {
			end = start.Add(d)
		}
	} else if allDay {
		end = start.AddDate(0, 0, 1)
	}
	e := calendar.Event{
		Start: start, End: end, AllDay: allDay, Zone: zoneName(startProp, start, allDay),
		Title: text(c, goical.PropSummary), Location: text(c, goical.PropLocation), Description: text(c, goical.PropDescription),
		Availability: availability(c),
	}
	if p := c.Props.Get(goical.PropOrganizer); p != nil {
		e.Organizer = person(*p)
	}
	for _, p := range c.Props[goical.PropAttendee] {
		e.Attendees = append(e.Attendees, person(p))
	}
	return e, nil
}

// rule is the recurrence set of a master, nil when it does not recur. Its
// start is the master's, in its own zone, so that the occurrences keep
// their wall-clock time across a change of daylight saving time.
func (f *File) rule(c *goical.Component, master calendar.Event) *rrule.Set {
	rp := c.Props.Get(goical.PropRecurrenceRule)
	rdates := values(c, goical.PropRecurrenceDates, f.zone)
	if rp == nil && len(rdates) == 0 {
		return nil
	}
	set := &rrule.Set{}
	if rp != nil {
		opt, err := rrule.StrToROptionInLocation(rp.Value, master.Start.Location())
		if err != nil {
			return nil // a rule that cannot be read: the event is read as a single one
		}
		opt.Dtstart = master.Start
		r, err := rrule.NewRRule(*opt)
		if err != nil {
			return nil // as above
		}
		set.RRule(r)
	} else {
		set.RDate(master.Start)
	}
	set.DTStart(master.Start)
	for _, t := range rdates {
		set.RDate(t)
	}
	for _, t := range values(c, goical.PropExceptionDates, f.zone) {
		set.ExDate(t)
	}
	return set
}

// availability maps a VEVENT (ADR 0080): Outlook's
// X-MICROSOFT-CDO-BUSYSTATUS when present, else a TENTATIVE status, else
// TRANSP (OPAQUE by default, RFC 5545); any other value is unknown.
func availability(c *goical.Component) calendar.Availability {
	switch strings.ToUpper(text(c, "X-MICROSOFT-CDO-BUSYSTATUS")) {
	case "":
	case "FREE":
		return calendar.AvailabilityFree
	case "TENTATIVE":
		return calendar.AvailabilityTentative
	case "BUSY":
		return calendar.AvailabilityBusy
	case "OOF":
		return calendar.AvailabilityOutOfOffice
	default:
		return calendar.AvailabilityUnknown
	}
	if strings.EqualFold(text(c, goical.PropStatus), "TENTATIVE") {
		return calendar.AvailabilityTentative
	}
	switch strings.ToUpper(text(c, goical.PropTransparency)) {
	case "", "OPAQUE":
		return calendar.AvailabilityBusy
	case "TRANSPARENT":
		return calendar.AvailabilityFree
	}
	return calendar.AvailabilityUnknown
}
