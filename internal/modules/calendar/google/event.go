package google

import (
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

// when is the start or the end of a Google event: a date (all-day,
// exclusive end) or an RFC 3339 date-time, and its zone.
type when struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

type person struct {
	Email          string `json:"email,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"`
	Self           bool   `json:"self,omitempty"`
}

// event is an event of the API.
type event struct {
	ID               string   `json:"id"`
	Status           string   `json:"status"`
	ETag             string   `json:"etag"`
	Summary          string   `json:"summary"`
	Description      string   `json:"description"`
	Location         string   `json:"location"`
	Start            when     `json:"start"`
	End              when     `json:"end"`
	Organizer        person   `json:"organizer"`
	Attendees        []person `json:"attendees"`
	RecurringEventID string   `json:"recurringEventId"`
	Recurrence       []string `json:"recurrence"`
	Transparency     string   `json:"transparency"`
	EventType        string   `json:"eventType"`
}

// dateLayout is an all-day value.
const dateLayout = "2006-01-02"

func (w when) time() (time.Time, bool, error) {
	if w.Date != "" {
		t, err := time.ParseInLocation(dateLayout, w.Date, time.UTC)
		return t, true, err //nolint:wrapcheck // wrapped by the caller
	}
	t, err := time.Parse(time.RFC3339, w.DateTime)
	return t, false, err //nolint:wrapcheck // wrapped by the caller
}

// toEvent is the port's event of calendarID.
func (e event) toEvent(calendarID string) (calendar.Event, error) {
	start, allDay, err := e.Start.time()
	if err != nil {
		return calendar.Event{}, fmt.Errorf("google: %w: unreadable start", calendar.ErrInvalidEvent)
	}
	end, _, err := e.End.time()
	if err != nil {
		end = start
	}
	id, err := calendar.EncodeID(idVersion, calendarID, e.ID)
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's sentinel
	}
	out := calendar.Event{
		ID: id, Calendar: calendarID, Start: start, End: end, AllDay: allDay, Zone: e.Start.TimeZone,
		Title: e.Summary, Location: e.Location, Description: e.Description,
		Organizer: calendar.Person{Name: e.Organizer.DisplayName, Address: e.Organizer.Email},
		Recurring: e.RecurringEventID != "" || len(e.Recurrence) > 0,
		Version:   e.ETag, Availability: e.availability(),
	}
	for _, a := range e.Attendees {
		out.Attendees = append(out.Attendees, calendar.Person{Name: a.DisplayName, Address: a.Email})
	}
	if e.RecurringEventID != "" {
		if series, err := calendar.EncodeID(idVersion, calendarID, e.RecurringEventID); err == nil {
			out.SeriesID = series
		}
	}
	return out, nil
}

// availability maps the event's type and transparency (ADR 0080): an
// out-of-office event, a working location (free), a tentative answer of
// the user, a transparent event (free), any other of a known type (busy);
// a type Google adds later is unknown.
func (e event) availability() calendar.Availability {
	switch e.EventType {
	case "outOfOffice":
		return calendar.AvailabilityOutOfOffice
	case "workingLocation":
		return calendar.AvailabilityFree
	case "", "default", "focusTime", "fromGmail", "birthday":
	default:
		return calendar.AvailabilityUnknown
	}
	for _, a := range e.Attendees {
		if a.Self && a.ResponseStatus == "tentative" {
			return calendar.AvailabilityTentative
		}
	}
	switch e.Transparency {
	case "transparent":
		return calendar.AvailabilityFree
	case "", "opaque":
		return calendar.AvailabilityBusy
	}
	return calendar.AvailabilityUnknown
}

// whenOf is a start or an end as the API takes it.
func whenOf(t time.Time, allDay bool, zone string) when {
	if allDay {
		return when{Date: t.UTC().Format(dateLayout)}
	}
	w := when{DateTime: t.Format(time.RFC3339), TimeZone: zone}
	return w
}

func people(ps []calendar.Person) []person {
	out := make([]person, 0, len(ps))
	for _, p := range ps {
		out = append(out, person{Email: p.Address, DisplayName: p.Name})
	}
	return out
}

// draftBody is a new event as the API takes it.
func draftBody(d calendar.Draft) map[string]any {
	body := map[string]any{
		"summary": d.Title,
		"start":   whenOf(d.Start, d.AllDay, d.Zone),
		"end":     whenOf(d.End, d.AllDay, d.Zone),
	}
	if d.Location != "" {
		body["location"] = d.Location
	}
	if d.Description != "" {
		body["description"] = d.Description
	}
	if len(d.Attendees) > 0 {
		body["attendees"] = people(d.Attendees)
	}
	return body
}

// patchBody is a change as the API takes it: the fields set only.
func patchBody(p calendar.Patch) map[string]any {
	body := map[string]any{}
	if p.Title != nil {
		body["summary"] = *p.Title
	}
	if p.Location != nil {
		body["location"] = *p.Location
	}
	if p.Description != nil {
		body["description"] = *p.Description
	}
	if p.Start != nil {
		allDay := p.AllDay != nil && *p.AllDay
		zone := ""
		if p.Zone != nil {
			zone = *p.Zone
		}
		body["start"] = whenOf(*p.Start, allDay, zone)
		end := *p.Start
		if p.End != nil {
			end = *p.End
		}
		body["end"] = whenOf(end, allDay, zone)
	}
	if p.Attendees != nil {
		body["attendees"] = people(*p.Attendees)
	}
	return body
}
