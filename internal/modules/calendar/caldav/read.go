package caldav

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	goical "github.com/emersion/go-ical"
	"github.com/emersion/go-webdav/caldav"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/ical"
)

// Calendars implements calendar.Calendar: the calendar collections of the
// server that hold events; the default one is the one the connect step
// chose.
func (a *Adapter) Calendars(ctx context.Context) ([]calendar.Info, error) {
	_, cals, err := a.dial(ctx)
	if err != nil {
		return nil, classify(err)
	}
	out := make([]calendar.Info, 0, len(cals))
	for _, c := range cals {
		name := c.Name
		if name == "" {
			name = path.Base(strings.TrimSuffix(c.Path, "/"))
		}
		out = append(out, calendar.Info{ID: c.Path, Name: name, ReadOnly: c.ReadOnly, Default: samePath(c.Path, a.cfg.Calendar)})
	}
	return out, nil
}

// samePath tells whether two collection paths name the same collection,
// with or without their trailing slash.
func samePath(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

// collection is the calendar of path among those found, false when the
// server has none there: an id is never a path the server did not list.
func collection(cals []caldav.Calendar, p string) (caldav.Calendar, bool) {
	for _, c := range cals {
		if samePath(c.Path, p) {
			return c, true
		}
	}
	return caldav.Calendar{}, false
}

// Events implements calendar.Calendar: a time-range query per calendar,
// the objects expanded locally in the window.
func (a *Adapter) Events(ctx context.Context, q calendar.Query) ([]calendar.Event, error) {
	c, cals, err := a.dial(ctx)
	if err != nil {
		return nil, classify(err)
	}
	var paths []string
	for _, cal := range cals {
		if len(q.Calendars) == 0 || containsPath(q.Calendars, cal.Path) {
			paths = append(paths, cal.Path)
		}
	}
	var out []calendar.Event
	for _, p := range paths {
		objs, err := c.QueryCalendar(ctx, p, &caldav.CalendarQuery{
			CompRequest: caldav.CalendarCompRequest{Name: goical.CompCalendar, AllProps: true, AllComps: true},
			CompFilter: caldav.CompFilter{Name: goical.CompCalendar, Comps: []caldav.CompFilter{{
				Name: goical.CompEvent, Start: q.From.UTC(), End: q.To.UTC(),
			}}},
		})
		if err != nil {
			return nil, classify(err)
		}
		for _, obj := range objs {
			evs, err := a.expand(p, obj, q.From, q.To)
			if err != nil {
				continue // an object that cannot be read is left out
			}
			for _, e := range evs {
				if calendar.MatchText(e, q.Text) {
					out = append(out, e)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func containsPath(list []string, p string) bool {
	for _, l := range list {
		if samePath(l, p) {
			return true
		}
	}
	return false
}

// parse reads a resource's VCALENDAR with calendar/ical.
func (a *Adapter) parse(obj caldav.CalendarObject) (*ical.File, error) {
	if obj.Data == nil {
		return nil, fmt.Errorf("%w: an empty resource", calendar.ErrEventNotFound)
	}
	var b bytes.Buffer
	if err := goical.NewEncoder(&b).Encode(obj.Data); err != nil {
		return nil, fmt.Errorf("%w: %w", calendar.ErrEventNotFound, err)
	}
	f, err := ical.Parse(&b, a.o.zone)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", calendar.ErrEventNotFound, err)
	}
	return f, nil
}

func (a *Adapter) expand(cal string, obj caldav.CalendarObject, from, to time.Time) ([]calendar.Event, error) {
	f, err := a.parse(obj)
	if err != nil {
		return nil, err
	}
	occs, err := f.Expand(from, to)
	if err != nil {
		return nil, err //nolint:wrapcheck // never fails
	}
	out := make([]calendar.Event, 0, len(occs))
	for _, o := range occs {
		e, err := event(cal, obj.Path, obj.ETag, o)
		if err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// event is the calendar event of an occurrence of the resource href.
func event(cal, href, etag string, o ical.Occurrence) (calendar.Event, error) {
	e := o.Event
	rid := ""
	if !o.RecurrenceID.IsZero() {
		rid = ical.FormatRecurrenceID(o.RecurrenceID, false)
	}
	id, err := calendar.EncodeID(idVersion, href, o.UID, rid)
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's errors
	}
	e.ID, e.Calendar, e.Version = id, cal, etag
	if rid != "" {
		if e.SeriesID, err = calendar.EncodeID(idVersion, href, o.UID, ""); err != nil {
			return calendar.Event{}, err //nolint:wrapcheck // the port's errors
		}
	}
	return e, nil
}

// ref is an event id, decoded: an absolute path on the server, never a
// URL of another one.
type ref struct {
	href, uid string
	rid       time.Time
}

func decode(id calendar.EventID) (ref, error) {
	parts, err := calendar.DecodeID(id, idVersion, 3)
	if err != nil {
		return ref{}, err //nolint:wrapcheck // the port's errors
	}
	href, uid := parts[0], parts[1]
	if !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") || strings.Contains(href, "://") || uid == "" || dotted(href) {
		return ref{}, calendar.ErrEventNotFound
	}
	rid, err := ical.ParseRecurrenceID(parts[2])
	if err != nil {
		return ref{}, calendar.ErrEventNotFound
	}
	return ref{href: href, uid: uid, rid: rid}, nil
}

// dotted tells whether href holds a dot segment, escaped or not: an id
// never climbs out of a calendar.
func dotted(href string) bool {
	unescaped, err := url.PathUnescape(href)
	if err != nil {
		return true
	}
	for _, h := range []string{href, unescaped} {
		for _, seg := range strings.Split(h, "/") {
			if seg == "." || seg == ".." {
				return true
			}
		}
	}
	return false
}

// inCalendar is the calendar collection of r among those discovered:
// ErrEventNotFound for an href outside them (a forged id).
func inCalendar(cals []caldav.Calendar, r ref) (caldav.Calendar, error) {
	col, ok := collection(cals, parent(r.href))
	if !ok {
		return caldav.Calendar{}, calendar.ErrEventNotFound
	}
	return col, nil
}

// parent is the collection of a resource: its calendar.
func parent(href string) string { return path.Dir(href) + "/" }

// Get implements calendar.Calendar.
func (a *Adapter) Get(ctx context.Context, id calendar.EventID) (calendar.Event, error) {
	r, err := decode(id)
	if err != nil {
		return calendar.Event{}, err
	}
	c, cals, err := a.dial(ctx)
	if err != nil {
		return calendar.Event{}, classify(err)
	}
	if _, err := inCalendar(cals, r); err != nil {
		return calendar.Event{}, err
	}
	obj, err := c.GetCalendarObject(ctx, r.href)
	if err != nil {
		return calendar.Event{}, classify(err)
	}
	f, err := a.parse(*obj)
	if err != nil {
		return calendar.Event{}, err
	}
	var o ical.Occurrence
	if r.rid.IsZero() {
		o, err = f.Series(r.uid)
	} else {
		o, err = f.Occurrence(r.uid, r.rid)
	}
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // ical.ErrNotFound wraps the port's
	}
	return event(parent(r.href), r.href, obj.ETag, o)
}
