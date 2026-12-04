package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// ViewEvent is the approval view of the writes: the event the write
// applies to, from the details, beside the arguments.
const ViewEvent ports.ViewType = "calendar"

// The approval details of a write (ADR 0080, § Preparation): the event as
// Prepare read it, and what the write applies to. They are plain text,
// cleaned (detailText), shown and never journaled.
const (
	DetailTitle     = "eventTitle"
	DetailStart     = "eventStart"
	DetailCalendar  = "eventCalendar"
	DetailRecurring = "eventRecurring"
	DetailApply     = "apply"
	// DetailAllDay tells that eventStart is a date.
	DetailAllDay = "eventAllDay"
)

// maxDetailRunes bounds one approval detail.
const maxDetailRunes = 200

// writeEffects: a write acts on the world; its result is the tool's own:
// the reference and the fields the model wrote.
var writeEffects = command.Effects{Impact: command.SideEffect, Output: command.Trusted}

// errReserved: the model set a field Prepare fills in.
var errReserved = fmt.Errorf("%w: account and version are filled in by the assistant; never set them", ErrInvalidQuery)

const eventProperties = `
    "title": {"type": "string", "minLength": 1, "maxLength": 500, "pattern": "^[^\\r\\n]*$", "description": "The title, on one line."},
    "start": {"type": "string", "minLength": 10, "description": "An RFC 3339 time with its offset (2026-11-30T09:00:00+01:00), or a date YYYY-MM-DD for an all-day event."},
    "end": {"type": "string", "minLength": 10, "description": "The end, in the same form as start: a time with its offset, or the day AFTER the last day of an all-day event."},
    "allDay": {"type": "boolean", "description": "An all-day event: start and end are dates. Omit: the form of start tells."},
    "timeZone": {"type": "string", "minLength": 1, "maxLength": 64, "description": "The IANA zone the event is written in (Europe/Paris); default: the user's."},
    "location": {"type": "string", "maxLength": 1000},
    "description": {"type": "string", "maxLength": 20000, "description": "Plain text."},
    "attendees": {"type": "array", "items": {"type": "string", "format": "email"}, "maxItems": 100, "description": "The attendees' addresses: they may be notified."}`

const createSchema = `{
  "type": "object",
  "required": ["title", "start", "end"],
  "properties": {
    "account": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$", "description": "The calendar account; required when the user has several and calendar is omitted."},
    "calendar": {"type": "string", "minLength": 3, "description": "The calendar, by its id in a calendar.list result; omit for the account's default calendar."},` + eventProperties + `
  },
  "additionalProperties": false
}`

const applyProperty = `
    "apply": {"type": "string", "enum": ["occurrence", "series"], "description": "occurrence: this occurrence only; series: the whole series of a recurring event. Required, even for a single event (occurrence)."}`

const reservedProperties = `
    "account": {"type": "string", "description": "Filled in by the assistant; never set it."},
    "version": {"type": "string", "description": "Filled in by the assistant; never set it."}`

const updateSchema = `{
  "type": "object",
  "required": ["id", "apply", "patch"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The event's id, as calendar.list, calendar.search or calendar.read gave it."},` + applyProperty + `,
    "patch": {
      "type": "object",
      "properties": {` + eventProperties + `
      },
      "additionalProperties": false,
      "description": "The fields that change; the others stay. start and end change together. With apply series, the series keeps its first date: only the time of day and the length that start and end give apply to every occurrence, and an all-day series stays all day, a timed one timed. attendees replaces the whole list: give every attendee the event keeps, not only the new ones."
    },` + reservedProperties + `
  },
  "additionalProperties": false
}`

const deleteSchema = `{
  "type": "object",
  "required": ["id", "apply"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The event's id, as calendar.list, calendar.search or calendar.read gave it."},` + applyProperty + `,` + reservedProperties + `
  },
  "additionalProperties": false
}`

// writeNote ends the descriptions of the writes.
const writeNote = " The user approves every change before it is made; attendees may be notified from the user's address."

// eventFields are the fields of an event a tool takes.
type eventFields struct {
	Title       *string   `json:"title"`
	Start       *string   `json:"start"`
	End         *string   `json:"end"`
	AllDay      *bool     `json:"allDay"`
	TimeZone    *string   `json:"timeZone"`
	Location    *string   `json:"location"`
	Description *string   `json:"description"`
	Attendees   *[]string `json:"attendees"`
}

// timing is the span of f, nil when f sets neither start nor end.
func (f eventFields) timing() (*span, error) {
	if f.Start == nil && f.End == nil {
		if f.AllDay != nil || f.TimeZone != nil {
			return nil, fmt.Errorf("%w: allDay and timeZone change with start and end", ErrInvalidQuery)
		}
		return nil, nil
	}
	if f.Start == nil || f.End == nil {
		return nil, fmt.Errorf("%w: start and end change together", ErrInvalidQuery)
	}
	s, err := parseSpan(*f.Start, *f.End, f.AllDay)
	return &s, err
}

func people(addresses []string) []Person {
	out := make([]Person, 0, len(addresses))
	for _, a := range addresses {
		out = append(out, Person{Address: a})
	}
	return out
}

// Creating.

type createTool struct{ a *Agenda }

var _ command.Preparer = createTool{}

func (createTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolCreate,
		Description: "Add a single event to one of the user's calendars (no recurring event). " +
			`The result is {"created": true, "id", "calendar"}.` + writeNote,
		InputSchema: json.RawMessage(createSchema),
		Activity:    &command.Activity{Object: "title"},
		View:        ViewEvent,
		OnceOnly:    true,
		Fixed:       []string{"account"},
	}
}

func (createTool) Effects() command.Effects { return writeEffects }

type createArgs struct {
	Account  string `json:"account"`
	Calendar string `json:"calendar"`
	eventFields
}

// target is the account and the calendar id of a creation: the account the
// calendar reference names, else the one named, else the only enabled one.
func (t createTool) target(in createArgs) (Account, string, error) {
	name, calendarID := in.Account, ""
	if in.Calendar != "" {
		account, id, ok := strings.Cut(in.Calendar, ":")
		if !ok || account == "" || id == "" {
			return Account{}, "", fmt.Errorf("%w: %q is not a calendar id of calendar.list", ErrInvalidQuery, in.Calendar)
		}
		if name != "" && name != account {
			return Account{}, "", fmt.Errorf("%w: the calendar %q is not in the account %s", ErrInvalidQuery, in.Calendar, name)
		}
		name, calendarID = account, id
	}
	if name != "" {
		acc, err := t.a.account(name)
		return acc, calendarID, err
	}
	all, err := t.a.accounts()
	if err != nil {
		return Account{}, "", err
	}
	if len(all) > 1 {
		ids := make([]string, 0, len(all))
		for _, acc := range all {
			ids = append(ids, acc.ID)
		}
		return Account{}, "", fmt.Errorf("%w; the accounts are: %s", ErrAccountRequired, strings.Join(ids, ", "))
	}
	return all[0], "", nil
}

// draft checks the fields of a creation and makes its draft.
func (t createTool) draft(in createArgs) (Draft, error) {
	sp, err := in.timing()
	if err != nil {
		return Draft{}, err
	}
	if sp == nil || in.Title == nil {
		return Draft{}, fmt.Errorf("%w: title, start and end are required", ErrInvalidQuery)
	}
	zone, err := zoneName(deref(in.TimeZone), t.a.Zone())
	if err != nil {
		return Draft{}, err
	}
	d := Draft{
		Title: *in.Title, Location: deref(in.Location), Description: deref(in.Description),
		Start: sp.Start, End: sp.End, AllDay: sp.AllDay, Zone: zone,
	}
	if in.Attendees != nil {
		d.Attendees = people(*in.Attendees)
	}
	return d, nil
}

// Prepare fills in the account from the settings only (ADR 0080, §
// Preparation): the one the calendar names, else the one named, else the
// only enabled one. A kind without an editor is refused before the
// approval; so is, after one bounded read of the account's calendars
// (targetCalendar), a read-only calendar or an account with no writable
// one. The details name the calendar the event goes to.
func (t createTool) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	var in createArgs
	if json.Unmarshal(args, &fields) != nil || json.Unmarshal(args, &in) != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolCreate, command.ErrInvalidArgs)
	}
	d, err := t.draft(in)
	if err != nil {
		return command.Prepared{}, toolError(ToolCreate, in.Account, err)
	}
	acc, calendarID, err := t.target(in)
	if err != nil {
		return command.Prepared{}, toolError(ToolCreate, in.Account, err)
	}
	if !t.a.writable(acc) {
		return command.Prepared{}, toolError(ToolCreate, acc.ID, ErrReadOnly)
	}
	info, err := t.a.targetCalendar(ctx, acc, calendarID)
	if err != nil {
		return command.Prepared{}, toolError(ToolCreate, acc.ID, err)
	}
	details := map[string]string{
		DetailTitle: detailText(d.Title), DetailStart: FormatTime(d.Start, d.AllDay, t.a.Zone()),
		DetailCalendar: detailText(info.Name), DetailAllDay: strconv.FormatBool(d.AllDay),
	}
	fields["account"], _ = json.Marshal(acc.ID) // a string always marshals
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolCreate, err)
	}
	return command.Prepared{Args: out, Details: details}, nil
}

type createdJSON struct {
	Created  bool   `json:"created"`
	ID       string `json:"id"`
	Calendar string `json:"calendar"`
}

// Run creates the approved event, once: in the calendar named, else the
// account's default one. A read-only calendar is refused.
func (t createTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in createArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolCreate, command.ErrInvalidArgs)
	}
	d, err := t.draft(in)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, in.Account, err)
	}
	acc, calendarID, err := t.target(in)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, in.Account, err)
	}
	ed, err := t.a.editor(acc)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	cal, err := t.a.open(acc)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	info, err := pickCalendar(ctx, cal, calendarID)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	id, err := ed.Create(ctx, info.ID, d)
	if err != nil {
		return command.Output{}, toolError(ToolCreate, acc.ID, err)
	}
	return output(ToolCreate, createdJSON{Created: true, ID: Ref(acc.ID, acc.Stamp, id), Calendar: RefOfCalendar(acc.ID, info.ID)})
}

// targetCalendar is the calendar a creation writes in (pickCalendar), read
// within LookupTimeout even if the adapter ignores its context.
func (a *Agenda) targetCalendar(ctx context.Context, acc Account, calendarID string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	type picked struct {
		info Info
		err  error
	}
	done := make(chan picked, 1)
	go func() {
		cal, err := a.open(acc)
		if err != nil {
			done <- picked{err: err}
			return
		}
		info, err := pickCalendar(ctx, cal, calendarID)
		done <- picked{info, err}
	}()
	select {
	case p := <-done:
		return p.info, p.err
	case <-ctx.Done():
		return Info{}, fmt.Errorf("calendar: %w", ctx.Err())
	}
}

// pickCalendar is the calendar id names, else the default one (the first
// writable one when the adapter marks none as default); a read-only one is
// refused.
func pickCalendar(ctx context.Context, cal Calendar, id string) (Info, error) {
	infos, err := cal.Calendars(ctx)
	if err != nil {
		return Info{}, err //nolint:wrapcheck // the port's errors
	}
	i := slices.IndexFunc(infos, func(c Info) bool { return c.ID == id })
	if id == "" {
		if i = slices.IndexFunc(infos, func(c Info) bool { return c.Default }); i < 0 {
			i = slices.IndexFunc(infos, func(c Info) bool { return !c.ReadOnly })
		}
	}
	switch {
	case i < 0 && id != "":
		return Info{}, fmt.Errorf("%w: no calendar %q", ErrInvalidQuery, id)
	case i < 0:
		return Info{}, fmt.Errorf("%w: no calendar can be written", ErrReadOnly)
	case infos[i].ReadOnly:
		return Info{}, fmt.Errorf("%w: the calendar %s", ErrReadOnly, infos[i].Name)
	}
	return infos[i], nil
}

// Updating and deleting.

// changeArgs are the arguments update and delete share: the event, what
// the write applies to, and what Prepare fills in.
type changeArgs struct {
	ID      string `json:"id"`
	Apply   Apply  `json:"apply"`
	Account string `json:"account"`
	Version string `json:"version"`
}

// changeFixed are the arguments of update and delete the user cannot
// edit in the approval: the event Prepare read and its version.
var changeFixed = []string{"id", "apply", "account", "version"}

// prepareChange is the preparation of an update or a delete (ADR 0080, §
// Preparation): the account of the reference, stamp checked; a kind
// without an editor refused; then one bounded lookup of the event the
// write applies to (Resolve), and of the account's calendars, whose
// read-only one is refused before the approval. The prepared arguments
// name that event (the series, for apply series), its account and its
// version; the details show it.
//
// adjust, when not nil, may rewrite the prepared arguments from the event
// read, before they are shown.
func (a *Agenda) prepareChange(ctx context.Context, tool string, args json.RawMessage, adjust func(Event, map[string]json.RawMessage) error) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	var in changeArgs
	if json.Unmarshal(args, &fields) != nil || json.Unmarshal(args, &in) != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", tool, command.ErrInvalidArgs)
	}
	if _, set := fields["account"]; set {
		return command.Prepared{}, toolError(tool, "", errReserved)
	}
	if _, set := fields["version"]; set {
		return command.Prepared{}, toolError(tool, "", errReserved)
	}
	acc, id, err := a.resolve(in.ID)
	if err != nil {
		name, _, _, _ := ParseRef(in.ID) // an invalid reference names no account
		return command.Prepared{}, toolError(tool, name, err)
	}
	if !a.writable(acc) {
		return command.Prepared{}, toolError(tool, acc.ID, ErrReadOnly)
	}
	target, calendarName, err := a.lookup(ctx, acc, id, in.Apply)
	if err != nil {
		return command.Prepared{}, toolError(tool, acc.ID, err)
	}
	if adjust != nil {
		if err := adjust(target, fields); err != nil {
			return command.Prepared{}, toolError(tool, acc.ID, err)
		}
	}
	zone := a.Zone()
	details := map[string]string{
		DetailTitle: detailText(target.Title), DetailStart: FormatTime(target.Start, target.AllDay, zone),
		DetailCalendar: detailText(calendarName), DetailRecurring: strconv.FormatBool(target.Recurring),
		DetailApply: string(in.Apply), DetailAllDay: strconv.FormatBool(target.AllDay),
	}
	fields["id"], _ = json.Marshal(Ref(acc.ID, acc.Stamp, target.ID)) // strings always marshal
	fields["account"], _ = json.Marshal(acc.ID)
	fields["version"], _ = json.Marshal(target.Version)
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", tool, err)
	}
	return command.Prepared{Args: out, Details: details}, nil
}

// lookup reads, within LookupTimeout even if the adapter ignores its
// context, the event a write applies to and the name of its calendar. A
// series named with apply occurrence is refused: the write would change
// the whole series. A read-only calendar is refused.
func (a *Agenda) lookup(ctx context.Context, acc Account, id EventID, apply Apply) (Event, string, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	type found struct {
		e    Event
		name string
		err  error
	}
	done := make(chan found, 1)
	go func() {
		e, name, err := a.lookupSync(ctx, acc, id, apply)
		done <- found{e, name, err}
	}()
	select {
	case f := <-done:
		return f.e, f.name, f.err
	case <-ctx.Done():
		return Event{}, "", fmt.Errorf("calendar: %w", ctx.Err())
	}
}

func (a *Agenda) lookupSync(ctx context.Context, acc Account, id EventID, apply Apply) (Event, string, error) {
	cal, err := a.open(acc)
	if err != nil {
		return Event{}, "", err
	}
	target, err := Resolve(ctx, cal, id, apply)
	if err != nil {
		return Event{}, "", err
	}
	if apply == ApplyOccurrence && target.Recurring && target.SeriesID == "" {
		return Event{}, "", fmt.Errorf("%w: this id names the whole series: give apply series, or the id of one occurrence", ErrInvalidQuery)
	}
	if w, ok := cal.(OccurrenceWriter); ok && apply == ApplyOccurrence && target.SeriesID != "" && !w.WritesOccurrences() {
		return Event{}, "", fmt.Errorf("%w: the kind %s cannot change one occurrence of a recurring event alone, only its series", ErrReadOnly, acc.Kind)
	}
	infos, err := cal.Calendars(ctx)
	if err != nil {
		return Event{}, "", err //nolint:wrapcheck // the port's errors
	}
	name := target.Calendar
	for _, info := range infos {
		if info.ID != target.Calendar {
			continue
		}
		if info.ReadOnly {
			return Event{}, "", fmt.Errorf("%w: the calendar %s", ErrReadOnly, info.Name)
		}
		name = info.Name
	}
	return target, name, nil
}

// changeTarget is the account and the event an approved update or delete
// writes: the prepared ones, the account resolved again from the
// settings, stamp checked.
func (a *Agenda) changeTarget(tool string, in changeArgs) (Account, EventID, Editor, error) {
	acc, id, err := a.resolve(in.ID)
	if err != nil {
		name, _, _, _ := ParseRef(in.ID)
		return Account{}, "", nil, toolError(tool, name, err)
	}
	if in.Account != acc.ID {
		return Account{}, "", nil, toolError(tool, acc.ID, fmt.Errorf("%w: the account is not the event's", ErrInvalidQuery))
	}
	ed, err := a.editor(acc)
	if err != nil {
		return Account{}, "", nil, toolError(tool, acc.ID, err)
	}
	return acc, id, ed, nil
}

type updateTool struct{ a *Agenda }

var _ command.Preparer = updateTool{}

func (updateTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolUpdate,
		Description: "Change an event of the user's calendars: its title, time, location, description or attendees. " +
			"apply says whether the change is for this occurrence only or for the whole series of a recurring event; " +
			"a series keeps its first date: a new start and end change only its time of day and its length. " +
			"attendees replaces the whole list of attendees. " +
			"An event changed since it was read is never overwritten: read it again. " +
			`The result is {"updated": true, "id", "apply"}.` + writeNote,
		InputSchema: json.RawMessage(updateSchema),
		Activity:    &command.Activity{},
		View:        ViewEvent,
		OnceOnly:    true,
		Fixed:       changeFixed,
	}
}

func (updateTool) Effects() command.Effects { return writeEffects }

type updateArgs struct {
	changeArgs
	Patch eventFields `json:"patch"`
}

// patch checks the fields of an update and makes its patch.
func (t updateTool) patch(in updateArgs) (Patch, error) {
	f := in.Patch
	sp, err := f.timing()
	if err != nil {
		return Patch{}, err
	}
	p := Patch{Title: f.Title, Location: f.Location, Description: f.Description}
	if sp != nil {
		zone, err := zoneName(deref(f.TimeZone), t.a.Zone())
		if err != nil {
			return Patch{}, err
		}
		p.Start, p.End, p.AllDay, p.Zone = &sp.Start, &sp.End, &sp.AllDay, &zone
	}
	if f.Attendees != nil {
		ps := people(*f.Attendees)
		p.Attendees = &ps
	}
	if p == (Patch{}) {
		return Patch{}, fmt.Errorf("%w: the patch changes nothing", ErrInvalidQuery)
	}
	return p, nil
}

// Prepare checks the patch, then reads the event the update applies to
// (prepareChange). A new start and end of a series are moved onto its
// first date (seriesTiming), so the approval shows what is written.
func (t updateTool) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	var in updateArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolUpdate, command.ErrInvalidArgs)
	}
	p, err := t.patch(in)
	if err != nil {
		return command.Prepared{}, toolError(ToolUpdate, "", err)
	}
	if in.Apply != ApplySeries || p.Start == nil {
		return t.a.prepareChange(ctx, ToolUpdate, args, nil)
	}
	return t.a.prepareChange(ctx, ToolUpdate, args, func(target Event, fields map[string]json.RawMessage) error {
		if err := seriesTiming(&p, target); err != nil {
			return err
		}
		var patch map[string]json.RawMessage
		if err := json.Unmarshal(fields["patch"], &patch); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidQuery, err)
		}
		zone, _ := time.LoadLocation(*p.Zone)                                   // checked by patch
		patch["start"], _ = json.Marshal(FormatTime(*p.Start, *p.AllDay, zone)) // strings always marshal
		patch["end"], _ = json.Marshal(FormatTime(*p.End, *p.AllDay, zone))
		fields["patch"], _ = json.Marshal(patch) // raw messages of valid JSON always marshal
		return nil
	})
}

// seriesTiming moves the start and end p sets onto the series s (ADR
// 0080, E29-5): a series keeps its first date, and takes only the time of
// day, in p's zone, and the length p gives; past occurrences never
// vanish. A switch between all day and timed is refused. A p that sets no
// start, or an s that is not recurring, is left as it is.
func seriesTiming(p *Patch, s Event) error {
	if p.Start == nil || !s.Recurring {
		return nil
	}
	if *p.AllDay != s.AllDay {
		return fmt.Errorf("%w: a series keeps its form: an all-day series stays all day, a timed one timed", ErrInvalidQuery)
	}
	length := p.End.Sub(*p.Start)
	var start time.Time
	if s.AllDay {
		d := s.Start.UTC()
		start = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	} else {
		zone, err := time.LoadLocation(*p.Zone)
		if err != nil {
			return fmt.Errorf("%w: %q is not an IANA time zone", ErrInvalidQuery, *p.Zone)
		}
		first, clock := s.Start.In(zone), p.Start.In(zone)
		start = time.Date(first.Year(), first.Month(), first.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, zone)
	}
	end := start.Add(length)
	p.Start, p.End = &start, &end
	return nil
}

type changedJSON struct {
	Updated bool   `json:"updated,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
	ID      string `json:"id"`
	Apply   Apply  `json:"apply"`
}

// Run writes the approved patch, once, with the prepared version as
// If-Match: an event changed since is calendar.event_changed.
func (t updateTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in updateArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolUpdate, command.ErrInvalidArgs)
	}
	p, err := t.patch(in)
	if err != nil {
		return command.Output{}, toolError(ToolUpdate, "", err)
	}
	acc, id, ed, err := t.a.changeTarget(ToolUpdate, in.changeArgs)
	if err != nil {
		return command.Output{}, err
	}
	if in.Apply == ApplySeries && p.Start != nil {
		// The arguments may have been edited in the approval: the series
		// keeps its first date whatever the start says.
		if err := t.a.onSeries(ctx, acc, id, &p); err != nil {
			return command.Output{}, toolError(ToolUpdate, acc.ID, err)
		}
	}
	if err := ed.Update(ctx, id, p, in.Version); err != nil {
		return command.Output{}, toolError(ToolUpdate, acc.ID, err)
	}
	return output(ToolUpdate, changedJSON{Updated: true, ID: in.ID, Apply: in.Apply})
}

// onSeries reads the series id names and moves p onto it (seriesTiming).
func (a *Agenda) onSeries(ctx context.Context, acc Account, id EventID, p *Patch) error {
	cal, err := a.open(acc)
	if err != nil {
		return err
	}
	s, err := cal.Get(ctx, id)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors
	}
	return seriesTiming(p, s)
}

type deleteTool struct{ a *Agenda }

var _ command.Preparer = deleteTool{}

func (deleteTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolDelete,
		Description: "Delete an event of the user's calendars. apply says whether this occurrence only is deleted, " +
			"or the whole series of a recurring event. An event changed since it was read is never deleted: read it again. " +
			`The result is {"deleted": true, "id", "apply"}.` + writeNote,
		InputSchema: json.RawMessage(deleteSchema),
		Activity:    &command.Activity{},
		View:        ViewEvent,
		OnceOnly:    true,
		Fixed:       changeFixed,
	}
}

func (deleteTool) Effects() command.Effects { return writeEffects }

// Prepare reads the event the deletion applies to (prepareChange).
func (t deleteTool) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	return t.a.prepareChange(ctx, ToolDelete, args, nil)
}

// Run deletes the approved event, once, with the prepared version as
// If-Match: an event changed since is calendar.event_changed.
func (t deleteTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in changeArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolDelete, command.ErrInvalidArgs)
	}
	acc, id, ed, err := t.a.changeTarget(ToolDelete, in)
	if err != nil {
		return command.Output{}, err
	}
	if err := ed.Delete(ctx, id, in.Version); err != nil {
		return command.Output{}, toolError(ToolDelete, acc.ID, err)
	}
	return output(ToolDelete, changedJSON{Deleted: true, ID: in.ID, Apply: in.Apply})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// detailText is external text made safe to show on one line, as ADR 0026
// says: valid UTF-8, C0 and C1 controls and the line and paragraph
// separators (U+2028, U+2029) turned into spaces, the bidi marks,
// overrides and isolates (U+200E, U+200F, U+061C, U+202A–U+202E,
// U+2066–U+2069) removed, spaces collapsed, at most maxDetailRunes runes.
func detailText(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r >= 0x7f && r <= 0x9f, r == 0x2028, r == 0x2029:
			return ' '
		case r == 0x200e, r == 0x200f, r == 0x061c, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxDetailRunes {
		s = string([]rune(s)[:maxDetailRunes])
	}
	return s
}
