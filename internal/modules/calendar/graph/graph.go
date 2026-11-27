// Package graph is the Microsoft Graph adapter of the calendar.Calendar
// and calendar.Editor ports, over Graph v1.0 and net/http (ADR 0080).
//
// Every request carries an access token of the calendar account's own
// refresh token, on the Outlook account's client and tenant: the Outlook
// account's token is never used. Every request asks for immutable ids
// (Prefer: IdType="ImmutableId") and for bodies as text; a body Graph still
// gives as HTML is turned into text. Reads expand recurring events
// server-side (calendarView). An event's opaque id is its ImmutableId
// (EncodeID, version 1): an occurrence's id writes that occurrence, the
// series master's the whole series. A write sends the event's etag as
// If-Match. Event contents are never logged.
package graph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calhttp"
	"github.com/easycraft/kleia/internal/oauth"
)

// BaseURL is Microsoft Graph of the signed-in user.
const BaseURL = "https://graph.microsoft.com/v1.0/me"

// ScopeCalendars is the calendar scope (ADR 0080): the events of every
// calendar of the user, read and written.
const ScopeCalendars = "Calendars.ReadWrite"

// Scopes are the scopes a microsoft calendar account signs in with: a
// refresh token, the profile, the calendars. Nothing of the mail.
var Scopes = []string{oauth.ScopeOfflineAccess, oauth.ScopeUserRead, ScopeCalendars}

// idVersion is the version byte of the adapter's event ids.
const idVersion = 1

// pageSize is the page of one request; maxPages bounds a listing.
const (
	pageSize = 100
	maxPages = 20
)

// Preferences sent with every request.
const (
	preferImmutableID = `IdType="ImmutableId"`
	preferText        = `outlook.body-content-type="text"`
)

// eventFields are the fields read of an event.
const eventFields = "id,subject,body,location,start,end,isAllDay,organizer,attendees,type,seriesMasterId,showAs,isCancelled,originalStartTimeZone"

// Option configures the adapter (tests only).
type Option func(*calhttp.Client)

// WithBaseURL sets Graph's base URL, …/v1.0/me.
func WithBaseURL(u string) Option { return func(c *calhttp.Client) { c.Base = u } }

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) Option {
	return func(c *calhttp.Client) {
		if h != nil {
			c.HTTP = h
		}
	}
}

// Adapter is the calendars of one microsoft account: a calendar.Calendar
// and a calendar.Editor.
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
	c := calhttp.New("graph", BaseURL, tokens)
	c.Headers = http.Header{"Prefer": {preferImmutableID, preferText}}
	for _, opt := range opts {
		opt(c)
	}
	return &Adapter{c: c}, nil
}

// page is a page of a Graph collection.
type page[T any] struct {
	Value    []T    `json:"value"`
	NextLink string `json:"@odata.nextLink"`
}

// each reads every page of a collection, at most maxPages, until stop.
func each[T any](ctx context.Context, c *calhttp.Client, path string, q url.Values, visit func(T) (stop bool)) error {
	r := calhttp.Request{Method: http.MethodGet, Path: path, Query: q}
	for range maxPages {
		var p page[T]
		if err := c.Do(ctx, r, &p); err != nil {
			return err //nolint:wrapcheck // classified by calhttp
		}
		for _, v := range p.Value {
			if visit(v) {
				return nil
			}
		}
		if p.NextLink == "" {
			return nil
		}
		r = calhttp.Request{Method: http.MethodGet, Path: p.NextLink}
	}
	return nil
}

// calendarEntry is a calendar of the user.
type calendarEntry struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	CanEdit           bool   `json:"canEdit"`
	IsDefaultCalendar bool   `json:"isDefaultCalendar"`
}

// Calendars implements calendar.Calendar.
func (a *Adapter) Calendars(ctx context.Context) ([]calendar.Info, error) {
	var out []calendar.Info
	err := each(ctx, a.c, "calendars", url.Values{"$select": {"id,name,canEdit,isDefaultCalendar"}, "$top": {fmt.Sprint(pageSize)}},
		func(e calendarEntry) bool {
			out = append(out, calendar.Info{ID: e.ID, Name: e.Name, ReadOnly: !e.CanEdit, Default: e.IsDefaultCalendar})
			return false
		})
	return out, err
}

// Events implements calendar.Calendar: the calendarView of each calendar
// asked (every calendar when none is), merged by start.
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
		events, err := a.view(ctx, id, q)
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

// view is the calendarView of one calendar: its occurrences in the window,
// at most q.Limit. Graph filters no text there: MatchText does.
func (a *Adapter) view(ctx context.Context, calendarID string, q calendar.Query) ([]calendar.Event, error) {
	params := url.Values{
		"startDateTime": {q.From.UTC().Format(graphTime) + "Z"}, "endDateTime": {q.To.UTC().Format(graphTime) + "Z"},
		"$top": {fmt.Sprint(pageSize)}, "$orderby": {"start/dateTime"}, "$select": {eventFields},
	}
	var out []calendar.Event
	err := each(ctx, a.c, "calendars/"+url.PathEscape(calendarID)+"/calendarView", params, func(e event) bool {
		if e.IsCancelled {
			return false
		}
		ev, err := e.toEvent(calendarID)
		if err != nil || !calendar.MatchText(ev, q.Text) {
			return false // an event Graph could not date, or whose id is too long
		}
		out = append(out, ev)
		return q.Limit > 0 && len(out) >= q.Limit
	})
	return out, err
}

// decode reads an id of the adapter: an ImmutableId.
func decode(id calendar.EventID) (string, error) {
	parts, err := calendar.DecodeID(id, idVersion, 1)
	if err != nil {
		return "", err //nolint:wrapcheck // the port's sentinel
	}
	if parts[0] == "" {
		return "", calendar.ErrEventNotFound
	}
	return parts[0], nil
}

// Get implements calendar.Calendar; the event's calendar comes with it.
func (a *Adapter) Get(ctx context.Context, id calendar.EventID) (calendar.Event, error) {
	ev, err := decode(id)
	if err != nil {
		return calendar.Event{}, err
	}
	var e struct {
		event
		Calendar struct {
			ID string `json:"id"`
		} `json:"calendar"`
	}
	q := url.Values{"$select": {eventFields}, "$expand": {"calendar($select=id)"}}
	if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: "events/" + url.PathEscape(ev), Query: q}, &e); err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // classified by calhttp
	}
	if e.IsCancelled {
		return calendar.Event{}, fmt.Errorf("graph: %w: cancelled", calendar.ErrEventNotFound)
	}
	return e.toEvent(e.Calendar.ID)
}

// Create implements calendar.Editor.
func (a *Adapter) Create(ctx context.Context, calendarID string, d calendar.Draft) (calendar.EventID, error) {
	if calendarID == "" {
		return "", fmt.Errorf("graph: %w: no calendar", calendar.ErrInvalidEvent)
	}
	var e event
	path := "calendars/" + url.PathEscape(calendarID) + "/events"
	if err := a.c.Do(ctx, calhttp.Request{Method: http.MethodPost, Path: path, Body: draftBody(d)}, &e); err != nil {
		return "", err //nolint:wrapcheck // classified by calhttp
	}
	return calendar.EncodeID(idVersion, e.ID) //nolint:wrapcheck // the port's sentinel
}

// Update implements calendar.Editor.
func (a *Adapter) Update(ctx context.Context, id calendar.EventID, p calendar.Patch, version string) error {
	ev, err := decode(id)
	if err != nil {
		return err
	}
	return a.c.Do(ctx, calhttp.Request{ //nolint:wrapcheck // classified by calhttp
		Method: http.MethodPatch, Path: "events/" + url.PathEscape(ev), Body: patchBody(p), IfMatch: version,
	}, nil)
}

// Delete implements calendar.Editor.
func (a *Adapter) Delete(ctx context.Context, id calendar.EventID, version string) error {
	ev, err := decode(id)
	if err != nil {
		return err
	}
	return a.c.Do(ctx, calhttp.Request{ //nolint:wrapcheck // classified by calhttp
		Method: http.MethodDelete, Path: "events/" + url.PathEscape(ev), IfMatch: version,
	}, nil)
}

// profile is GET /me: the signed-in address.
type profile struct {
	Mail              string `json:"mail"`
	UserPrincipalName string `json:"userPrincipalName"`
}

func (a *Adapter) profile(ctx context.Context) (profile, error) {
	var p profile
	err := a.c.Do(ctx, calhttp.Request{Method: http.MethodGet, Path: "", Query: url.Values{"$select": {"mail,userPrincipalName"}}}, &p)
	return p, err //nolint:wrapcheck // classified by calhttp
}

// sameAddress compares two addresses, ignoring case.
func sameAddress(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
