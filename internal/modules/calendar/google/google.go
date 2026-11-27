// Package google is the Google Calendar adapter of the calendar.Calendar
// and calendar.Editor ports, over the Calendar API v3 and net/http (ADR
// 0080).
//
// Every request carries an access token of the calendar account's own
// refresh token: the Gmail account's is never used. Reads expand recurring
// events server-side (singleEvents=true). An event's opaque id is its
// calendar id and its event or instance id (EncodeID, version 1). A write
// sends the event's etag as If-Match and notifies its attendees
// (sendUpdates=all): an instance id writes that occurrence, the series id
// the whole series. Event contents are never logged.
package google

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calhttp"
)

// BaseURL is the Calendar API v3.
const BaseURL = "https://www.googleapis.com/calendar/v3"

// The calendar scopes (ADR 0080): the events, read and written, and the
// list of calendars, read. Nothing of Gmail.
const (
	ScopeEvents       = "https://www.googleapis.com/auth/calendar.events"
	ScopeCalendarList = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
)

// Scopes are the scopes a google calendar account signs in with.
var Scopes = []string{ScopeEvents, ScopeCalendarList}

// idVersion is the version byte of the adapter's event ids.
const idVersion = 1

// pageSize is the page of one events request; maxPages bounds a listing
// without a limit.
const (
	pageSize = 250
	maxPages = 10
)

// Option configures the adapter (tests only).
type Option func(*calhttp.Client)

// WithBaseURL sets the API's base URL, …/calendar/v3.
func WithBaseURL(u string) Option { return func(c *calhttp.Client) { c.Base = u } }

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) Option {
	return func(c *calhttp.Client) {
		if h != nil {
			c.HTTP = h
		}
	}
}

// Adapter is the calendars of one google account: a calendar.Calendar and a
// calendar.Editor.
type Adapter struct {
	c *calhttp.Client
}

var (
	_ calendar.Calendar = (*Adapter)(nil)
	_ calendar.Editor   = (*Adapter)(nil)
)

// New is the adapter of acc, its access tokens from tokens.
func New(acc calendar.Account, tokens calhttp.Tokens, opts ...Option) (*Adapter, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", calendar.ErrInvalidAccount)
	}
	return newAdapter(tokens, opts)
}

func newAdapter(tokens calhttp.Tokens, opts []Option) (*Adapter, error) {
	if tokens == nil {
		return nil, fmt.Errorf("%w: no token source", calendar.ErrInvalidAccount)
	}
	c := calhttp.New("google", BaseURL, tokens)
	for _, opt := range opts {
		opt(c)
	}
	return &Adapter{c: c}, nil
}

// calendarListEntry is an entry of calendarList.
type calendarListEntry struct {
	ID              string `json:"id"`
	Summary         string `json:"summary"`
	SummaryOverride string `json:"summaryOverride"`
	AccessRole      string `json:"accessRole"`
	Primary         bool   `json:"primary"`
}

func (e calendarListEntry) info() calendar.Info {
	name := e.SummaryOverride
	if name == "" {
		name = e.Summary
	}
	return calendar.Info{
		ID: e.ID, Name: name, Default: e.Primary,
		ReadOnly: e.AccessRole != "owner" && e.AccessRole != "writer",
	}
}

// Calendars implements calendar.Calendar.
func (a *Adapter) Calendars(ctx context.Context) ([]calendar.Info, error) {
	var out []calendar.Info
	page := ""
	for range maxPages {
		q := url.Values{"maxResults": {"250"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var resp struct {
			Items         []calendarListEntry `json:"items"`
			NextPageToken string              `json:"nextPageToken"`
		}
		if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: "users/me/calendarList", Query: q}, &resp); err != nil {
			return nil, err //nolint:wrapcheck // classified by calhttp
		}
		for _, e := range resp.Items {
			out = append(out, e.info())
		}
		if page = resp.NextPageToken; page == "" {
			break
		}
	}
	return out, nil
}

// primary is the id of the account's primary calendar: its address.
func (a *Adapter) primary(ctx context.Context) (string, error) {
	var e calendarListEntry
	if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: "users/me/calendarList/primary"}, &e); err != nil {
		return "", err //nolint:wrapcheck // classified by calhttp
	}
	return e.ID, nil
}

// Events implements calendar.Calendar: the occurrences of each calendar
// asked (every calendar of the list when none is), merged by start.
func (a *Adapter) Events(ctx context.Context, q calendar.Query) ([]calendar.Event, error) {
	ids := q.Calendars
	if len(ids) == 0 {
		infos, err := a.Calendars(ctx)
		if err != nil {
			return nil, err
		}
		for _, i := range infos {
			ids = append(ids, i.ID)
		}
	}
	var out []calendar.Event
	for _, id := range ids {
		events, err := a.events(ctx, id, q)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// events are the occurrences of one calendar, at most q.Limit. Google's q
// matches whole words only: the text is matched here (MatchText), as for
// every other source.
func (a *Adapter) events(ctx context.Context, calendarID string, q calendar.Query) ([]calendar.Event, error) {
	params := url.Values{
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {fmt.Sprint(pageSize)},
		"timeMin": {q.From.Format(time.RFC3339)}, "timeMax": {q.To.Format(time.RFC3339)},
	}
	var out []calendar.Event
	for range maxPages {
		var resp struct {
			Items         []event `json:"items"`
			NextPageToken string  `json:"nextPageToken"`
		}
		path := "calendars/" + url.PathEscape(calendarID) + "/events"
		if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: path, Query: params}, &resp); err != nil {
			return nil, err //nolint:wrapcheck // classified by calhttp
		}
		for _, e := range resp.Items {
			if e.Status == "cancelled" {
				continue
			}
			ev, err := e.toEvent(calendarID)
			if err != nil {
				continue // an event Google could not date, or whose id is too long
			}
			if calendar.MatchText(ev, q.Text) {
				out = append(out, ev)
			}
		}
		if q.Limit > 0 && len(out) >= q.Limit {
			return out[:q.Limit], nil
		}
		if resp.NextPageToken == "" {
			break
		}
		params.Set("pageToken", resp.NextPageToken)
	}
	return out, nil
}

// decode reads an id of the adapter: its calendar and its event.
func decode(id calendar.EventID) (calendarID, eventID string, err error) {
	parts, err := calendar.DecodeID(id, idVersion, 2)
	if err != nil {
		return "", "", err //nolint:wrapcheck // the port's sentinel
	}
	if parts[0] == "" || parts[1] == "" {
		return "", "", calendar.ErrEventNotFound
	}
	return parts[0], parts[1], nil
}

func eventPath(calendarID, eventID string) string {
	return "calendars/" + url.PathEscape(calendarID) + "/events/" + url.PathEscape(eventID)
}

// Get implements calendar.Calendar.
func (a *Adapter) Get(ctx context.Context, id calendar.EventID) (calendar.Event, error) {
	cal, ev, err := decode(id)
	if err != nil {
		return calendar.Event{}, err
	}
	var e event
	if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: eventPath(cal, ev)}, &e); err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // classified by calhttp
	}
	if e.Status == "cancelled" {
		return calendar.Event{}, fmt.Errorf("google: %w: cancelled", calendar.ErrEventNotFound)
	}
	return e.toEvent(cal)
}

// notify tells Google to send the attendees the change, from the user's
// account.
var notify = url.Values{"sendUpdates": {"all"}}

// Create implements calendar.Editor.
func (a *Adapter) Create(ctx context.Context, calendarID string, d calendar.Draft) (calendar.EventID, error) {
	if calendarID == "" {
		return "", fmt.Errorf("google: %w: no calendar", calendar.ErrInvalidEvent)
	}
	body := draftBody(d)
	var e event
	path := "calendars/" + url.PathEscape(calendarID) + "/events"
	if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodPost, Path: path, Query: notify, Body: body}, &e); err != nil {
		return "", err //nolint:wrapcheck // classified by calhttp
	}
	return calendar.EncodeID(idVersion, calendarID, e.ID) //nolint:wrapcheck // the port's sentinel
}

// Update implements calendar.Editor.
func (a *Adapter) Update(ctx context.Context, id calendar.EventID, p calendar.Patch, version string) error {
	cal, ev, err := decode(id)
	if err != nil {
		return err
	}
	body := patchBody(p)
	return a.c.Do(ctx, calhttp.Request{ //nolint:wrapcheck // classified by calhttp
		Method: http.MethodPatch, Path: eventPath(cal, ev), Query: notify, Body: body, IfMatch: version,
	}, nil)
}

// Delete implements calendar.Editor.
func (a *Adapter) Delete(ctx context.Context, id calendar.EventID, version string) error {
	cal, ev, err := decode(id)
	if err != nil {
		return err
	}
	return a.c.Do(ctx, calhttp.Request{ //nolint:wrapcheck // classified by calhttp
		Method: http.MethodDelete, Path: eventPath(cal, ev), Query: notify, IfMatch: version,
	}, nil)
}

// sameAddress compares two addresses, ignoring case.
func sameAddress(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
