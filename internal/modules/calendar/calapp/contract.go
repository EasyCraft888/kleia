package calapp

import (
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

// The JSON contract of the scripts, the same for both apps. Instants are
// ISO 8601 in UTC; the dates of an all-day event the app's local
// midnights, and its end exclusive.

// Account is an account of the app, as the accounts script reports it
// (classic Outlook only): the StoreID of its delivery store, its name and
// its addresses.
type Account struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// Calendar is a calendar of the app.
type Calendar struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Writable bool   `json:"writable"`
	Default  bool   `json:"default"`
}

// Person is an organizer or an attendee.
type Person struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// Event is an event as a script prints it: a single event, a series
// (Calendar: Recurrence set, not expanded) or an occurrence the app
// expanded (Outlook: Occurrence is its original start).
type Event struct {
	Calendar string `json:"calendar"`
	// UID is the app's id of the event: Calendar's uid, Outlook's EntryID
	// of the series for an occurrence.
	UID          string   `json:"uid"`
	Occurrence   string   `json:"occurrence,omitempty"`
	Start        string   `json:"start"`
	End          string   `json:"end"`
	AllDay       bool     `json:"allDay"`
	Title        string   `json:"title"`
	Location     string   `json:"location"`
	Description  string   `json:"description"`
	Organizer    Person   `json:"organizer"`
	Attendees    []Person `json:"attendees"`
	Recurrence   string   `json:"recurrence,omitempty"`
	Excluded     []string `json:"excluded,omitempty"`
	Recurring    bool     `json:"recurring"`
	Version      string   `json:"version"`
	Availability string   `json:"availability"`
}

// The inputs of the scripts.
type (
	// accountIn names the account (empty for Calendar).
	accountIn struct {
		Account string `json:"account"`
	}
	// eventsIn is a window on some calendars, all of them when empty.
	eventsIn struct {
		Account   string   `json:"account"`
		Calendars []string `json:"calendars"`
		From      string   `json:"from"`
		To        string   `json:"to"`
	}
	// eventIn names an event: its calendar, its uid and, for an
	// occurrence Outlook expanded, its original start.
	eventIn struct {
		Account    string `json:"account"`
		Calendar   string `json:"calendar"`
		UID        string `json:"uid"`
		Occurrence string `json:"occurrence"`
	}
	// fields are what a create sets, and what an update changes when set.
	// Start and End are instants, or the dates "YYYY-MM-DD" of an all-day
	// event.
	fields struct {
		Title       *string `json:"title,omitempty"`
		Location    *string `json:"location,omitempty"`
		Description *string `json:"description,omitempty"`
		Start       *string `json:"start,omitempty"`
		End         *string `json:"end,omitempty"`
		AllDay      *bool   `json:"allDay,omitempty"`
	}
	createIn struct {
		Account  string `json:"account"`
		Calendar string `json:"calendar"`
		Set      fields `json:"set"`
	}
	updateIn struct {
		eventIn
		Version string `json:"version"`
		Set     fields `json:"set"`
	}
	deleteIn struct {
		eventIn
		Version string `json:"version"`
	}
)

// The outputs of the scripts.
type (
	accountsOut struct {
		Accounts []Account `json:"accounts"`
	}
	calendarsOut struct {
		Calendars []Calendar `json:"calendars"`
	}
	eventsOut struct {
		Events []Event `json:"events"`
	}
	eventOut struct {
		Event Event `json:"event"`
	}
	createdOut struct {
		UID string `json:"uid"`
	}
)

// Iso is an instant as the scripts read and print it.
func Iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// parseIso reads an instant a script printed.
func parseIso(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err //nolint:wrapcheck // the caller wraps it
	}
	return t, nil
}

// day is the date of an all-day event as the scripts read it.
func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

// availabilities are the values the scripts print.
var availabilities = map[string]calendar.Availability{
	"busy":          calendar.AvailabilityBusy,
	"free":          calendar.AvailabilityFree,
	"tentative":     calendar.AvailabilityTentative,
	"out_of_office": calendar.AvailabilityOutOfOffice,
}
