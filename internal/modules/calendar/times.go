package calendar

import (
	"fmt"
	"strings"
	"time"
)

// The forms of a time the tools take (ADR 0080, § Time zones): a timed
// value is RFC 3339 with an offset, an all-day value a date. A time
// without an offset is floating: it is refused, never read in some zone.

// ParseBound reads a bound of a window: a date is midnight of that day in
// zone, an RFC 3339 time with an offset is that instant. An empty bound is
// the zero time (the default).
func ParseBound(s string, zone *time.Location) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, date, err := parseWhen(s)
	if err != nil {
		return time.Time{}, err
	}
	if date {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone), nil
	}
	return t, nil
}

// parseWhen reads a date (YYYY-MM-DD, at midnight UTC) or an RFC 3339
// time with an offset; date tells which.
func parseWhen(s string) (time.Time, bool, error) {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, true, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, false, nil
	}
	if _, err := time.Parse("2006-01-02T15:04:05", strings.SplitN(s, ".", 2)[0]); err == nil {
		return time.Time{}, false, fmt.Errorf("%w: %q is a floating time: give its offset (2026-11-30T09:00:00+01:00) or a date (2026-11-30)", ErrInvalidQuery, s)
	}
	return time.Time{}, false, fmt.Errorf("%w: %q is neither an RFC 3339 time with an offset nor a date YYYY-MM-DD", ErrInvalidQuery, s)
}

// span is the start and end of an event as a tool takes them: both dates
// for an all-day event (end exclusive), both times with an offset for a
// timed one. allDay, when given, must agree with their form; otherwise
// the form tells.
type span struct {
	Start, End time.Time
	AllDay     bool
}

func parseSpan(start, end string, allDay *bool) (span, error) {
	s, sDate, err := parseWhen(start)
	if err != nil {
		return span{}, err
	}
	e, eDate, err := parseWhen(end)
	if err != nil {
		return span{}, err
	}
	if sDate != eDate {
		return span{}, fmt.Errorf("%w: start and end are both dates (all day) or both times", ErrInvalidQuery)
	}
	if allDay != nil && *allDay != sDate {
		if *allDay {
			return span{}, fmt.Errorf("%w: an all-day event takes dates YYYY-MM-DD, the end excluded", ErrInvalidQuery)
		}
		return span{}, fmt.Errorf("%w: a timed event takes RFC 3339 times with an offset", ErrInvalidQuery)
	}
	if !e.After(s) {
		return span{}, fmt.Errorf("%w: the event ends before it starts (an all-day end is the day after the last one)", ErrInvalidQuery)
	}
	return span{Start: s, End: e, AllDay: sDate}, nil
}

// zoneName checks an IANA zone a tool was given; empty is the user's.
func zoneName(name string, user *time.Location) (string, error) {
	if name == "" {
		return user.String(), nil
	}
	if _, err := time.LoadLocation(name); err != nil || name == "Local" {
		return "", fmt.Errorf("%w: %q is not an IANA time zone", ErrInvalidQuery, name)
	}
	return name, nil
}

// FormatTime is how the tools write an event's start or end: the date of
// an all-day event, else the instant in zone, RFC 3339.
func FormatTime(t time.Time, allDay bool, zone *time.Location) string {
	if t.IsZero() {
		return ""
	}
	if allDay {
		return t.UTC().Format(time.DateOnly)
	}
	return t.In(zone).Format(time.RFC3339)
}
