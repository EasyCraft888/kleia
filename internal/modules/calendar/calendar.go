package calendar

import (
	"context"
	"time"
)

// Calendar is the reading side of one account's calendars (ADR 0080). Its
// adapters read only: nothing a Calendar does changes an event.
type Calendar interface {
	// Calendars lists the account's calendars.
	Calendars(ctx context.Context) ([]Info, error)
	// Events lists the occurrences of q's window, recurring events
	// expanded, sorted by start, at most q.Limit when it is positive. An
	// adapter may filter on q.Text server-side or not: the module applies
	// MatchText to what it returns.
	Events(ctx context.Context, q Query) ([]Event, error)
	// Get reads one event: an occurrence or a series. An unknown or stale
	// id is ErrEventNotFound.
	Get(ctx context.Context, id EventID) (Event, error)
}

// Editor is the writing side of one account's calendars. A write names an
// occurrence or a series by its id, and applies to what it names: the
// occurrence alone, or the whole series (Resolve). version is the event's
// Version as read: a write sends it as If-Match, and an event changed since
// is ErrEventChanged, never overwritten.
type Editor interface {
	// Create adds an event to the calendar calendarID; recurring events
	// are not created (ADR 0080).
	Create(ctx context.Context, calendarID string, d Draft) (EventID, error)
	// Update changes the fields p sets.
	Update(ctx context.Context, id EventID, p Patch, version string) error
	// Delete removes the event.
	Delete(ctx context.Context, id EventID, version string) error
}

// OccurrenceWriter is implemented by the adapters that tell whether their
// Editor writes one occurrence of a series alone. One that does not
// (Calendar, whose dictionary writes only the series) has a write with
// apply occurrence refused as read-only before its approval; an adapter
// that does not implement it writes occurrences.
type OccurrenceWriter interface {
	WritesOccurrences() bool
}

// Info is one calendar of an account.
type Info struct {
	ID   string
	Name string
	// ReadOnly: the account may read the calendar but not write it.
	ReadOnly bool
	// Default is the account's main calendar: where an event is created
	// when none is named.
	Default bool
}

// Query is a window of occurrences, on some calendars (all of them when
// empty), matching a text (none when empty).
type Query struct {
	Calendars []string
	// From is inclusive, To exclusive: an occurrence is in the window when
	// it ends after From and starts before To.
	From, To time.Time
	Text     string
	// Limit bounds the occurrences returned; 0 for no bound.
	Limit int
}

// EventID is the adapter's opaque id of an occurrence or of a series
// (EncodeID): base64url, version byte first, at most MaxIDLength bytes.
type EventID string

// Availability is how an event shows the user's time (ADR 0080): a closed
// enum, mapped per provider; a value without a mapping is
// AvailabilityUnknown. It is read-only in V0.
type Availability string

// Availabilities.
const (
	AvailabilityBusy        Availability = "busy"
	AvailabilityFree        Availability = "free"
	AvailabilityTentative   Availability = "tentative"
	AvailabilityOutOfOffice Availability = "out_of_office"
	AvailabilityUnknown     Availability = "unknown"
)

// Person is an organizer or an attendee: a display name and an address,
// either possibly empty.
type Person struct {
	Name, Address string
}

// Event is one occurrence of an event, or a series. Everything it holds is
// third-party content.
type Event struct {
	ID EventID
	// Calendar is the id of its calendar, when the adapter knows it.
	Calendar string
	// Start and End are instants for a timed event. For an all-day event
	// they are dates at midnight UTC, End exclusive: only their date
	// counts.
	Start, End time.Time
	AllDay     bool
	// Zone is the event's IANA time zone, when the provider gives one.
	Zone        string
	Title       string
	Location    string
	Description string // plain text
	Organizer   Person
	Attendees   []Person
	// Recurring: an occurrence of a recurring event, or the series itself.
	Recurring bool
	// SeriesID is the id of the series of an occurrence; empty for a
	// series and for a single event.
	SeriesID EventID
	// Version is the event's etag, sent back as If-Match by a write.
	Version      string
	Availability Availability
}

// Draft is a new event. Start and End follow Event's convention.
type Draft struct {
	Title, Location, Description string
	Start, End                   time.Time
	AllDay                       bool
	// Zone is the IANA zone the event is written in; the user's when
	// empty.
	Zone      string
	Attendees []Person
}

// Patch is a change to an event: the fields set change, the others stay.
// Start, End and AllDay change together, when Start is set.
type Patch struct {
	Title, Location, Description *string
	Start, End                   *time.Time
	AllDay                       *bool
	Zone                         *string
	Attendees                    *[]Person
}

// Apply is what a write on a recurring event applies to (ADR 0080):
// required by the tools, with no default.
type Apply string

// Applies.
const (
	ApplyOccurrence Apply = "occurrence"
	ApplySeries     Apply = "series"
)

// Resolve reads the event a write applies to: the event id names itself,
// or, for ApplySeries on an occurrence, its series. Its ID and Version are
// what the Editor is given.
func Resolve(ctx context.Context, c Calendar, id EventID, apply Apply) (Event, error) {
	e, err := c.Get(ctx, id)
	if err != nil {
		return Event{}, err //nolint:wrapcheck // the port's errors
	}
	if apply == ApplySeries && e.SeriesID != "" {
		return c.Get(ctx, e.SeriesID) //nolint:wrapcheck // the port's errors
	}
	return e, nil
}
