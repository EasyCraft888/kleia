package graph

import (
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/winzone"
)

// graphTime is Graph's dateTime, without a zone: the zone is beside it.
const graphTime = "2006-01-02T15:04:05.9999999"

// dateTimeZone is Graph's dateTimeTimeZone.
type dateTimeZone struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

// in reads the value in its zone, an IANA or a Windows name (winzone),
// UTC when Graph names one Go does not know.
func (d dateTimeZone) in() (time.Time, error) {
	loc := time.UTC
	if l, ok := winzone.Location(d.TimeZone); ok {
		loc = l
	}
	t, err := time.ParseInLocation(graphTime, d.DateTime, loc)
	return t, err //nolint:wrapcheck // wrapped by the caller
}

type emailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
}

type recipient struct {
	EmailAddress emailAddress `json:"emailAddress"`
	Type         string       `json:"type,omitempty"`
}

// event is an event of Graph.
type event struct {
	ID      string `json:"id"`
	ETag    string `json:"@odata.etag"`
	Subject string `json:"subject"`
	Body    struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
	Location struct {
		DisplayName string `json:"displayName"`
	} `json:"location"`
	Start                 dateTimeZone `json:"start"`
	End                   dateTimeZone `json:"end"`
	IsAllDay              bool         `json:"isAllDay"`
	Organizer             recipient    `json:"organizer"`
	Attendees             []recipient  `json:"attendees"`
	Type                  string       `json:"type"`
	SeriesMasterID        string       `json:"seriesMasterId"`
	ShowAs                string       `json:"showAs"`
	IsCancelled           bool         `json:"isCancelled"`
	OriginalStartTimeZone string       `json:"originalStartTimeZone"`
}

// date is the date of an all-day value, at midnight UTC.
func date(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// toEvent is the port's event of calendarID.
func (e event) toEvent(calendarID string) (calendar.Event, error) {
	start, err := e.Start.in()
	if err != nil {
		return calendar.Event{}, fmt.Errorf("graph: %w: unreadable start", calendar.ErrInvalidEvent)
	}
	end, err := e.End.in()
	if err != nil {
		end = start
	}
	if e.IsAllDay {
		start, end = date(start), date(end)
	}
	id, err := calendar.EncodeID(idVersion, e.ID)
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's sentinel
	}
	description := e.Body.Content
	if e.Body.ContentType == "html" {
		description = htmlText(description)
	}
	out := calendar.Event{
		ID: id, Calendar: calendarID, Start: start, End: end, AllDay: e.IsAllDay,
		Title: e.Subject, Location: e.Location.DisplayName, Description: description,
		Organizer: calendar.Person{Name: e.Organizer.EmailAddress.Name, Address: e.Organizer.EmailAddress.Address},
		Recurring: e.Type == "occurrence" || e.Type == "exception" || e.Type == "seriesMaster",
		Version:   e.ETag, Availability: availability(e.ShowAs),
	}
	// Graph names the zone the event was created in as Windows does
	// ("W. Europe Standard Time"): Zone is its IANA name; an all-day
	// event has none.
	if l, ok := winzone.Location(e.OriginalStartTimeZone); ok && !e.IsAllDay {
		out.Zone = l.String()
	}
	for _, a := range e.Attendees {
		out.Attendees = append(out.Attendees, calendar.Person{Name: a.EmailAddress.Name, Address: a.EmailAddress.Address})
	}
	if e.SeriesMasterID != "" && e.Type != "seriesMaster" {
		if series, err := calendar.EncodeID(idVersion, e.SeriesMasterID); err == nil {
			out.SeriesID = series
		}
	}
	return out, nil
}

// availability maps showAs (ADR 0080); working elsewhere, Graph's unknown
// and any value Graph adds later are unknown.
func availability(showAs string) calendar.Availability {
	switch showAs {
	case "free":
		return calendar.AvailabilityFree
	case "tentative":
		return calendar.AvailabilityTentative
	case "busy":
		return calendar.AvailabilityBusy
	case "oof":
		return calendar.AvailabilityOutOfOffice
	}
	return calendar.AvailabilityUnknown
}

// valueOf is a start or an end as Graph takes it: in the event's zone
// (UTC when none), an all-day value at midnight.
func valueOf(t time.Time, allDay bool, zone string) dateTimeZone {
	if allDay {
		return dateTimeZone{DateTime: date(t).Format("2006-01-02T15:04:05"), TimeZone: "UTC"}
	}
	loc := time.UTC
	if zone != "" {
		if l, err := time.LoadLocation(zone); err == nil {
			loc = l
		} else {
			zone = ""
		}
	}
	if zone == "" {
		zone = "UTC"
	}
	return dateTimeZone{DateTime: t.In(loc).Format("2006-01-02T15:04:05"), TimeZone: zone}
}

func recipients(ps []calendar.Person) []recipient {
	out := make([]recipient, 0, len(ps))
	for _, p := range ps {
		out = append(out, recipient{EmailAddress: emailAddress{Name: p.Name, Address: p.Address}, Type: "required"})
	}
	return out
}

type textBody struct {
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
}

// draftBody is a new event as Graph takes it.
func draftBody(d calendar.Draft) map[string]any {
	body := map[string]any{
		"subject":  d.Title,
		"start":    valueOf(d.Start, d.AllDay, d.Zone),
		"end":      valueOf(d.End, d.AllDay, d.Zone),
		"isAllDay": d.AllDay,
	}
	if d.Description != "" {
		body["body"] = textBody{ContentType: "text", Content: d.Description}
	}
	if d.Location != "" {
		body["location"] = map[string]string{"displayName": d.Location}
	}
	if len(d.Attendees) > 0 {
		body["attendees"] = recipients(d.Attendees)
	}
	return body
}

// patchBody is a change as Graph takes it: the fields set only.
func patchBody(p calendar.Patch) map[string]any {
	body := map[string]any{}
	if p.Title != nil {
		body["subject"] = *p.Title
	}
	if p.Description != nil {
		body["body"] = textBody{ContentType: "text", Content: *p.Description}
	}
	if p.Location != nil {
		body["location"] = map[string]string{"displayName": *p.Location}
	}
	if p.Start != nil {
		allDay := p.AllDay != nil && *p.AllDay
		zone := ""
		if p.Zone != nil {
			zone = *p.Zone
		}
		end := *p.Start
		if p.End != nil {
			end = *p.End
		}
		body["start"], body["end"], body["isAllDay"] = valueOf(*p.Start, allDay, zone), valueOf(end, allDay, zone), allDay
	}
	if p.Attendees != nil {
		body["attendees"] = recipients(*p.Attendees)
	}
	return body
}
