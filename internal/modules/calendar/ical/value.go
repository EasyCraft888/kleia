package ical

import (
	"time"

	goical "github.com/emersion/go-ical"
)

// ReadTime reads a DTSTART, a DTEND, a RECURRENCE-ID or an EXDATE as Parse
// does, for an adapter that rewrites a VEVENT (CalDAV): a date at
// midnight UTC with true, a time of its TZID, UTC, or a floating one in
// zone (UTC when nil).
func ReadTime(p *goical.Prop, zone *time.Location) (time.Time, bool, error) {
	if zone == nil {
		zone = time.UTC
	}
	return readTime(p, zone)
}
