package caldav

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	goical "github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/ical"
)

// productID is the PRODID of the resources Kleia creates.
const productID = "-//Kleia//Calendar//EN"

const localLayout = "20060102T150405"

// Create implements calendar.Editor: a new resource <uid>.ics in the
// calendar, never overwriting one (If-None-Match: *). Its times are
// written in UTC, its dates as dates.
func (a *Adapter) Create(ctx context.Context, calendarID string, d calendar.Draft) (calendar.EventID, error) {
	if !d.End.After(d.Start) {
		return "", fmt.Errorf("%w: the end is not after the start", calendar.ErrInvalidEvent)
	}
	c, cals, err := a.dial(ctx)
	if err != nil {
		return "", classify(err)
	}
	if calendarID == "" {
		calendarID = a.cfg.Calendar
	}
	col, ok := collection(cals, calendarID)
	if !ok {
		return "", fmt.Errorf("%w: no calendar %q on the server", calendar.ErrInvalidEvent, calendarID)
	}
	if col.ReadOnly {
		return "", fmt.Errorf("caldav: %w", calendar.ErrReadOnly)
	}
	uid, err := newUID()
	if err != nil {
		return "", err
	}
	now := a.o.now().UTC()
	ev := goical.NewComponent(goical.CompEvent)
	ev.Props.SetText(goical.PropUID, uid)
	ev.Props.SetDateTime(goical.PropDateTimeStamp, now)
	ev.Props.Set(timeProp(goical.PropDateTimeStart, d.Start, d.AllDay, nil))
	ev.Props.Set(timeProp(goical.PropDateTimeEnd, d.End, d.AllDay, nil))
	setText(ev, goical.PropSummary, d.Title)
	setText(ev, goical.PropLocation, d.Location)
	setText(ev, goical.PropDescription, d.Description)
	setAttendees(ev, d.Attendees)
	cal := goical.NewCalendar()
	cal.Props.SetText(goical.PropVersion, "2.0")
	cal.Props.SetText(goical.PropProductID, productID)
	cal.Children = append(cal.Children, ev)
	href := strings.TrimSuffix(col.Path, "/") + "/" + uid + ".ics"
	if _, err := c.PutCalendarObject(ctx, href, cal, &caldav.PutCalendarObjectOptions{IfNoneMatch: "*"}); err != nil {
		return "", classify(err)
	}
	return calendar.EncodeID(idVersion, href, uid, "") //nolint:wrapcheck // the port's errors
}

func newUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("caldav: uid: %w", err)
	}
	return hex.EncodeToString(b) + "@kleia", nil
}

// Update implements calendar.Editor: the series' master VEVENT rewritten,
// or the occurrence's override, added when it has none yet; the resource
// written back with If-Match.
func (a *Adapter) Update(ctx context.Context, id calendar.EventID, p calendar.Patch, version string) error {
	r, c, obj, err := a.open(ctx, id, version)
	if err != nil {
		return err
	}
	target, err := a.target(obj, r)
	if err != nil {
		return err
	}
	var before *goical.Prop
	if r.rid.IsZero() && p.Start != nil {
		if s := target.Props.Get(goical.PropDateTimeStart); s != nil {
			cp := *s
			before = &cp
		}
	}
	if err := a.apply(target, p); err != nil {
		return err
	}
	if before != nil {
		a.shiftExceptions(obj.Data, r.uid, target, before)
	}
	return a.put(ctx, c, r.href, obj)
}

// shiftExceptions follows a move of the series master from the DTSTART
// before: every RECURRENCE-ID of its overrides and every EXDATE moves by
// the same wall-clock difference, in the zone of the DTSTART, so that each
// still names an occurrence the rule generates; the overrides keep their
// own start. Otherwise a moved series would show its overrides beside the
// occurrences they replaced, and its deleted occurrences again.
func (a *Adapter) shiftExceptions(cal *goical.Calendar, uid string, master *goical.Component, before *goical.Prop) {
	old, _, err := ical.ReadTime(before, a.o.zone)
	if err != nil {
		return
	}
	like := master.Props.Get(goical.PropDateTimeStart)
	start, allDay, err := ical.ReadTime(like, a.o.zone)
	if err != nil {
		return
	}
	from, to := old.Location(), start.Location()
	delta := wall(start, to).Sub(wall(old, from))
	if delta == 0 && from == to {
		return
	}
	shift := func(t time.Time) time.Time {
		w := wall(t, from).Add(delta)
		return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), w.Nanosecond(), to)
	}
	_, overrides := components(cal, uid)
	for _, o := range overrides {
		rid := o.Props.Get(goical.PropRecurrenceID)
		t, _, err := ical.ReadTime(rid, a.o.zone)
		if err != nil {
			continue
		}
		moved := timeProp(goical.PropRecurrenceID, shift(t), allDay, like)
		if r := rid.Params.Get("RANGE"); r != "" {
			moved.Params.Set("RANGE", r)
		}
		o.Props.Set(moved)
	}
	var excluded []time.Time
	for _, ex := range master.Props[goical.PropExceptionDates] {
		for _, v := range strings.Split(ex.Value, ",") {
			one := ex
			one.Value = strings.TrimSpace(v)
			if t, _, err := ical.ReadTime(&one, a.o.zone); err == nil {
				excluded = append(excluded, t)
			}
		}
	}
	if len(excluded) == 0 {
		return
	}
	master.Props.Del(goical.PropExceptionDates)
	for _, t := range excluded {
		master.Props.Add(timeProp(goical.PropExceptionDates, shift(t), allDay, like))
	}
}

// wall is the wall-clock time of t in loc, as a time of UTC: differences
// between walls ignore the changes of daylight saving time.
func wall(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), l.Nanosecond(), time.UTC)
}

// Delete implements calendar.Editor: a series or a single event removes
// its resource; an occurrence loses its override and gets an EXDATE on its
// master.
func (a *Adapter) Delete(ctx context.Context, id calendar.EventID, version string) error {
	r, c, obj, err := a.open(ctx, id, version)
	if err != nil {
		return err
	}
	master, overrides := components(obj.Data, r.uid)
	if r.rid.IsZero() {
		if master == nil {
			return calendar.ErrEventNotFound
		}
		return a.remove(ctx, c, r.href, obj.ETag)
	}
	f, err := a.parse(*obj)
	if err != nil {
		return err
	}
	if _, err := f.Occurrence(r.uid, r.rid); err != nil {
		return err //nolint:wrapcheck // ical.ErrNotFound wraps the port's
	}
	for _, o := range overrides {
		if a.isOccurrence(o, r.rid) {
			obj.Data.Children = without(obj.Data.Children, o)
		}
	}
	if master != nil {
		start := master.Props.Get(goical.PropDateTimeStart)
		_, allDay, _ := ical.ReadTime(start, a.o.zone)
		master.Props.Add(timeProp(goical.PropExceptionDates, r.rid, allDay, start))
		a.touch(master)
	}
	if !hasEvents(obj.Data) {
		return a.remove(ctx, c, r.href, obj.ETag)
	}
	return a.put(ctx, c, r.href, obj)
}

// open reads the resource of a write: on a calendar that can be written,
// unchanged since version was read.
func (a *Adapter) open(ctx context.Context, id calendar.EventID, version string) (ref, *caldav.Client, *caldav.CalendarObject, error) {
	r, err := decode(id)
	if err != nil {
		return ref{}, nil, nil, err
	}
	c, cals, err := a.dial(ctx)
	if err != nil {
		return ref{}, nil, nil, classify(err)
	}
	col, err := inCalendar(cals, r)
	if err != nil {
		return ref{}, nil, nil, err
	}
	if col.ReadOnly {
		return ref{}, nil, nil, fmt.Errorf("caldav: %w", calendar.ErrReadOnly)
	}
	obj, err := c.GetCalendarObject(ctx, r.href)
	if err != nil {
		return ref{}, nil, nil, classify(err)
	}
	if obj.Data == nil {
		return ref{}, nil, nil, calendar.ErrEventNotFound
	}
	if version != "" && obj.ETag != version {
		return ref{}, nil, nil, fmt.Errorf("caldav: %w", calendar.ErrEventChanged)
	}
	return r, c, obj, nil
}

func (a *Adapter) put(ctx context.Context, c *caldav.Client, href string, obj *caldav.CalendarObject) error {
	_, err := c.PutCalendarObject(ctx, href, obj.Data, &caldav.PutCalendarObjectOptions{IfMatch: match(obj.ETag)})
	return classify(err)
}

func (a *Adapter) remove(ctx context.Context, c *caldav.Client, href, etag string) error {
	return classify(c.RemoveAll(ctx, href, &webdav.RemoveAllOptions{IfMatch: match(etag)}))
}

// match is the If-Match of an ETag; none for a resource the server gave
// none.
func match(etag string) webdav.ConditionalMatch {
	if etag == "" {
		return ""
	}
	return webdav.ConditionalMatch(strconv.Quote(etag))
}

// components are the VEVENTs of uid: its master, and its overrides.
func components(cal *goical.Calendar, uid string) (*goical.Component, []*goical.Component) {
	var master *goical.Component
	var overrides []*goical.Component
	for _, c := range cal.Children {
		if c.Name != goical.CompEvent {
			continue
		}
		if v, _ := c.Props.Text(goical.PropUID); v != uid {
			continue
		}
		if c.Props.Get(goical.PropRecurrenceID) != nil {
			overrides = append(overrides, c)
		} else if master == nil {
			master = c
		}
	}
	return master, overrides
}

func hasEvents(cal *goical.Calendar) bool {
	for _, c := range cal.Children {
		if c.Name == goical.CompEvent {
			return true
		}
	}
	return false
}

func without(list []*goical.Component, c *goical.Component) []*goical.Component {
	out := list[:0]
	for _, x := range list {
		if x != c {
			out = append(out, x)
		}
	}
	return out
}

func (a *Adapter) isOccurrence(o *goical.Component, rid time.Time) bool {
	t, _, err := ical.ReadTime(o.Props.Get(goical.PropRecurrenceID), a.o.zone)
	return err == nil && t.Equal(rid)
}

// target is the VEVENT a write applies to: the master for a series or a
// single event, the occurrence's override, added from the master when the
// occurrence has none yet.
func (a *Adapter) target(obj *caldav.CalendarObject, r ref) (*goical.Component, error) {
	master, overrides := components(obj.Data, r.uid)
	if r.rid.IsZero() {
		if master == nil {
			return nil, calendar.ErrEventNotFound
		}
		return master, nil
	}
	for _, o := range overrides {
		if a.isOccurrence(o, r.rid) {
			return o, nil
		}
	}
	f, err := a.parse(*obj)
	if err != nil {
		return nil, err
	}
	occ, err := f.Occurrence(r.uid, r.rid)
	if err != nil || master == nil {
		return nil, calendar.ErrEventNotFound
	}
	o := override(master, occ, r.rid)
	obj.Data.Children = append(obj.Data.Children, o)
	return o, nil
}

// override is a new override of an occurrence: the master's properties
// without its rule, at the occurrence's RECURRENCE-ID, start and end,
// written in the form of the master's DTSTART.
func override(master *goical.Component, occ ical.Occurrence, rid time.Time) *goical.Component {
	o := goical.NewComponent(goical.CompEvent)
	skip := map[string]bool{
		goical.PropRecurrenceRule: true, goical.PropRecurrenceDates: true, goical.PropExceptionDates: true,
		goical.PropDateTimeStart: true, goical.PropDateTimeEnd: true, goical.PropDuration: true,
		goical.PropRecurrenceID: true, "EXRULE": true,
	}
	for name, props := range master.Props {
		if !skip[name] {
			o.Props[name] = append([]goical.Prop(nil), props...)
		}
	}
	like := master.Props.Get(goical.PropDateTimeStart)
	allDay := occ.Event.AllDay
	o.Props.Set(timeProp(goical.PropRecurrenceID, rid, allDay, like))
	o.Props.Set(timeProp(goical.PropDateTimeStart, occ.Event.Start, allDay, like))
	o.Props.Set(timeProp(goical.PropDateTimeEnd, occ.Event.End, allDay, like))
	return o
}

// apply changes the fields p sets on c.
func (a *Adapter) apply(c *goical.Component, p calendar.Patch) error {
	if p.Title != nil {
		setText(c, goical.PropSummary, *p.Title)
	}
	if p.Location != nil {
		setText(c, goical.PropLocation, *p.Location)
	}
	if p.Description != nil {
		setText(c, goical.PropDescription, *p.Description)
	}
	if p.Attendees != nil {
		setAttendees(c, *p.Attendees)
	}
	if p.Start != nil || p.End != nil {
		if err := a.reschedule(c, p); err != nil {
			return err
		}
	}
	a.touch(c)
	return nil
}

// reschedule moves c: a start without an end keeps its length; the times
// keep the zone of its DTSTART when Go knows it.
func (a *Adapter) reschedule(c *goical.Component, p calendar.Patch) error {
	like := c.Props.Get(goical.PropDateTimeStart)
	start, allDay, err := ical.ReadTime(like, a.o.zone)
	if err != nil {
		return fmt.Errorf("%w: %w", calendar.ErrInvalidEvent, err)
	}
	length := time.Duration(0)
	if e := c.Props.Get(goical.PropDateTimeEnd); e != nil {
		if end, _, err := ical.ReadTime(e, a.o.zone); err == nil {
			length = end.Sub(start)
		}
	} else if d := c.Props.Get(goical.PropDuration); d != nil {
		if v, err := d.Duration(); err == nil {
			length = v
		}
	} else if allDay {
		length = 24 * time.Hour
	}
	if p.AllDay != nil {
		allDay = *p.AllDay
	}
	if p.Start != nil {
		start = *p.Start
	}
	end := start.Add(length)
	if p.End != nil {
		end = *p.End
	}
	if !end.After(start) {
		return fmt.Errorf("%w: the end is not after the start", calendar.ErrInvalidEvent)
	}
	c.Props.Del(goical.PropDuration)
	c.Props.Set(timeProp(goical.PropDateTimeStart, start, allDay, like))
	c.Props.Set(timeProp(goical.PropDateTimeEnd, end, allDay, like))
	return nil
}

// touch bumps SEQUENCE, DTSTAMP and LAST-MODIFIED: the attendees' clients
// see a new version.
func (a *Adapter) touch(c *goical.Component) {
	seq := 0
	if p := c.Props.Get(goical.PropSequence); p != nil {
		seq, _ = p.Int()
	}
	sp := goical.NewProp(goical.PropSequence)
	sp.Value = strconv.Itoa(seq + 1)
	c.Props.Set(sp)
	now := a.o.now().UTC()
	c.Props.SetDateTime(goical.PropDateTimeStamp, now)
	c.Props.SetDateTime(goical.PropLastModified, now)
}

// timeProp is a date or date-time property of t: a date for an all-day
// value; a time of like's TZID when like has one Go knows (the resource
// already holds its VTIMEZONE); UTC otherwise.
func timeProp(name string, t time.Time, allDay bool, like *goical.Prop) *goical.Prop {
	p := goical.NewProp(name)
	if allDay {
		p.SetDate(t.UTC())
		return p
	}
	if like != nil && like.ValueType() != goical.ValueDate {
		tzid := like.Params.Get(goical.PropTimezoneID)
		if loc, ok := ical.LoadZone(tzid); ok {
			p.Params.Set(goical.PropTimezoneID, tzid)
			p.Value = t.In(loc).Format(localLayout)
			return p
		}
	}
	p.SetDateTime(t.UTC())
	return p
}

func setText(c *goical.Component, name, v string) {
	if v == "" {
		c.Props.Del(name)
		return
	}
	c.Props.SetText(name, v)
}

func setAttendees(c *goical.Component, people []calendar.Person) {
	c.Props.Del(goical.PropAttendee)
	for _, person := range people {
		if person.Address == "" {
			continue
		}
		p := goical.NewProp(goical.PropAttendee)
		p.Value = "mailto:" + person.Address
		if person.Name != "" {
			p.Params.Set(goical.ParamCommonName, person.Name)
		}
		c.Props.Add(p)
	}
}
