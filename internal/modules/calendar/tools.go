package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Names of the tools (E29-5, ADR 0080).
const (
	ToolList   = "calendar.list"
	ToolSearch = "calendar.search"
	ToolRead   = "calendar.read"
	ToolCreate = "calendar.create"
	ToolUpdate = "calendar.update"
	ToolDelete = "calendar.delete"
)

// DefaultRules are the module's default permission levels: the read tools
// only look, so they need no validation of their own unless a rule of the
// user says otherwise. The writes have no rule: they are confirmed by
// default (policy.DefaultLevel), and once only.
var DefaultRules = []ports.PermissionRule{
	{Pattern: ToolList, Level: ports.LevelAuto},
	{Pattern: ToolSearch, Level: ports.LevelAuto},
	{Pattern: ToolRead, Level: ports.LevelAuto},
}

// Tools returns the tools of the module, built on one Agenda: they work
// for every kind through its factories.
func Tools(d Deps) []command.Handler {
	a := NewAgenda(d)
	return []command.Handler{
		listTool{a}, searchTool{a}, readTool{a},
		createTool{a}, updateTool{a}, deleteTool{a},
	}
}

// readEffects: everything an event holds is third-party content (ADR
// 0080, § What is untrusted), and reading changes nothing.
var readEffects = command.Effects{Impact: command.ReadOnly, Output: command.Untrusted, Source: ports.SourceCalendar}

const windowProperties = `
    "from": {"type": "string", "description": "Start of the window, included: a date YYYY-MM-DD (midnight in the user's zone) or an RFC 3339 time with its offset. Default: the start of today."},
    "to": {"type": "string", "description": "End of the window, excluded, in the same forms. Default: 7 days after from. A window spans at most 92 days."},
    "calendars": {"type": "array", "items": {"type": "string", "minLength": 3}, "maxItems": 50, "description": "Only these calendars, by the ids of a previous result's calendars; omit for every calendar."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum number of events in all (default 50)."}`

const listSchema = `{
  "type": "object",
  "properties": {` + windowProperties + `
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "required": ["text"],
  "properties": {
    "text": {"type": "string", "minLength": 1, "description": "Words searched in the title, the location, the description, the organizer and the attendees; every word must appear."},` + windowProperties + `
  },
  "additionalProperties": false
}`

const readSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The id of an event, or of a series, as calendar.list, calendar.search or calendar.read gave it."}
  },
  "additionalProperties": false
}`

// defaultLimit is the tools' limit when the model gives none.
const defaultLimit = 50

const listingNote = ` Recurring events are expanded: each occurrence is an event. The result is ` +
	`{"window": {from, to}, "now", "zone", "events": [{id, account, calendar, calendarName, title, start, end, allDay, zone, location, availability, recurring, series}], ` +
	`"calendars": [{id, account, name, readOnly, default}], "errors": [{account, error}], "limits": {limit, truncated}}. ` +
	`Times are in the user's zone ("zone"); an all-day event has dates, its end excluded. "now" is the current time: use it for "today" or "tomorrow". ` +
	`"series" is the id of an occurrence's series; "errors" lists the accounts that did not answer, by code; ` +
	`"limits" is present when more events were in the window than the limit: narrow the window. Read an event with calendar.read and its id.`

// Listing tools.

type listTool struct{ a *Agenda }

func (listTool) Spec() command.Spec {
	return command.Spec{
		Name:        ToolList,
		Description: "List the events of the user's calendars in a window of time." + listingNote,
		InputSchema: json.RawMessage(listSchema),
		Activity:    &command.Activity{},
	}
}

func (listTool) Effects() command.Effects { return readEffects }

type windowArgs struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Calendars []string `json:"calendars"`
	Limit     int      `json:"limit"`
}

func (t listTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in windowArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolList, command.ErrInvalidArgs)
	}
	return listing(ctx, t.a, ToolList, in, "")
}

type searchTool struct{ a *Agenda }

func (searchTool) Spec() command.Spec {
	return command.Spec{
		Name:        ToolSearch,
		Description: "Search the events of the user's calendars in a window of time by words." + listingNote,
		InputSchema: json.RawMessage(searchSchema),
		Activity:    &command.Activity{Object: "text"},
	}
}

func (searchTool) Effects() command.Effects { return readEffects }

func (t searchTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		windowArgs
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSearch, command.ErrInvalidArgs)
	}
	if strings.TrimSpace(in.Text) == "" {
		return command.Output{}, fmt.Errorf("%s: %w: text is empty", ToolSearch, command.ErrInvalidArgs)
	}
	return listing(ctx, t.a, ToolSearch, in.windowArgs, in.Text)
}

type windowJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type listedJSON struct {
	ID           string `json:"id"`
	Account      string `json:"account"`
	Calendar     string `json:"calendar,omitempty"`
	CalendarName string `json:"calendarName,omitempty"`
	Title        string `json:"title"`
	Start        string `json:"start"`
	End          string `json:"end"`
	AllDay       bool   `json:"allDay"`
	Zone         string `json:"zone,omitempty"`
	Location     string `json:"location,omitempty"`
	Availability string `json:"availability"`
	Recurring    bool   `json:"recurring"`
	Series       string `json:"series,omitempty"`
}

type calendarJSON struct {
	ID       string `json:"id"`
	Account  string `json:"account"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
	Default  bool   `json:"default"`
}

type accountErrorJSON struct {
	Account string `json:"account"`
	Error   string `json:"error"`
}

type limitsJSON struct {
	Limit     int  `json:"limit"`
	Truncated bool `json:"truncated"`
}

type listingJSON struct {
	Window    windowJSON         `json:"window"`
	Now       string             `json:"now"`
	Zone      string             `json:"zone"`
	Events    []listedJSON       `json:"events"`
	Calendars []calendarJSON     `json:"calendars"`
	Errors    []accountErrorJSON `json:"errors,omitempty"`
	Limits    *limitsJSON        `json:"limits,omitempty"`
}

// listing runs a listing tool. Named calendars that fail, or every
// account failing, fail the call.
func listing(ctx context.Context, a *Agenda, tool string, in windowArgs, text string) (command.Output, error) {
	zone := a.Zone()
	from, errFrom := ParseBound(in.From, zone)
	to, errTo := ParseBound(in.To, zone)
	if err := errors.Join(errFrom, errTo); err != nil {
		return command.Output{}, toolError(tool, "", err)
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultLimit
	}
	page, err := a.Events(ctx, AgendaQuery{From: from, To: to, Calendars: in.Calendars, Text: text, Limit: limit})
	if err != nil {
		return command.Output{}, toolError(tool, "", err)
	}
	if len(page.Errors) > 0 && (len(in.Calendars) > 0 || page.AllFailed()) {
		e := page.Errors[0]
		return command.Output{}, toolError(tool, e.Account, e.Err)
	}
	out := listingJSON{
		Window: windowJSON{From: page.From.In(zone).Format(time.RFC3339), To: page.To.In(zone).Format(time.RFC3339)},
		Now:    page.Now.In(zone).Format(time.RFC3339), Zone: zone.String(),
		Events: make([]listedJSON, 0, len(page.Events)), Calendars: make([]calendarJSON, 0, len(page.Calendars)),
	}
	for _, l := range page.Events {
		out.Events = append(out.Events, listedOf(l, zone))
	}
	for _, c := range page.Calendars {
		out.Calendars = append(out.Calendars, calendarJSON{ID: c.Ref(), Account: c.Account, Name: c.Name, ReadOnly: c.ReadOnly, Default: c.Default})
	}
	for _, e := range page.Errors {
		out.Errors = append(out.Errors, accountErrorJSON{Account: e.Account, Error: string(e.Code().Code)})
	}
	if page.Truncated {
		out.Limits = &limitsJSON{Limit: page.Limit, Truncated: true}
	}
	return output(tool, out)
}

func listedOf(l Listed, zone *time.Location) listedJSON {
	availability := l.Availability
	if availability == "" {
		availability = AvailabilityUnknown
	}
	return listedJSON{
		ID: l.Ref(), Account: l.Account, Calendar: l.CalendarRef(), CalendarName: l.CalendarName,
		Title: l.Title, Start: FormatTime(l.Start, l.AllDay, zone), End: FormatTime(l.End, l.AllDay, zone),
		AllDay: l.AllDay, Zone: l.Zone, Location: l.Location, Availability: string(availability),
		Recurring: l.Recurring, Series: l.SeriesRef(),
	}
}

// Reading.

type readTool struct{ a *Agenda }

func (readTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolRead,
		Description: "Read one event of the user's calendars, or a whole series, by the id calendar.list or calendar.search gave. " +
			`The result is {"now", "zone", "event": {id, account, calendar, title, start, end, allDay, zone, location, availability, recurring, series, ` +
			`description, truncated, organizer, attendees}}: times are in the user's zone; the description is cut when long (truncated). ` +
			`Read the series of an occurrence with its "series" id.`,
		InputSchema: json.RawMessage(readSchema),
		Activity:    &command.Activity{},
	}
}

func (readTool) Effects() command.Effects { return readEffects }

// MaxDescriptionChars bounds the description calendar.read returns.
const MaxDescriptionChars = 8000

type eventJSON struct {
	listedJSON
	Description string   `json:"description"`
	Truncated   bool     `json:"truncated"`
	Organizer   string   `json:"organizer,omitempty"`
	Attendees   []string `json:"attendees"`
}

func (t readTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolRead, command.ErrInvalidArgs)
	}
	l, err := t.a.Event(ctx, in.ID)
	if err != nil {
		account, _, _, _ := ParseRef(in.ID) // an invalid reference names no account
		return command.Output{}, toolError(ToolRead, account, err)
	}
	zone := t.a.Zone()
	desc, cut := cutText(l.Description, MaxDescriptionChars)
	ev := eventJSON{
		listedJSON: listedOf(l, zone), Description: desc, Truncated: cut,
		Organizer: formatPerson(l.Organizer), Attendees: make([]string, 0, len(l.Attendees)),
	}
	for _, p := range l.Attendees {
		ev.Attendees = append(ev.Attendees, formatPerson(p))
	}
	return output(ToolRead, struct {
		Now   string    `json:"now"`
		Zone  string    `json:"zone"`
		Event eventJSON `json:"event"`
	}{Now: t.a.Now().In(zone).Format(time.RFC3339), Zone: zone.String(), Event: ev})
}

func formatPerson(p Person) string {
	switch {
	case p.Name == "":
		return p.Address
	case p.Address == "":
		return p.Name
	}
	return p.Name + " <" + p.Address + ">"
}

// cutText cuts s to at most n runes.
func cutText(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	return string([]rune(s)[:n]), true
}

// Shared.

// invalid are the errors due to the model's arguments.
var invalid = []error{ErrUnknownAccount, ErrInvalidRef, ErrInvalidQuery, ErrAccountRequired, ErrEventNotFound}

// told are the module's own errors whose whole text the model may read:
// they never carry what a server said.
var told = []error{ErrUnknownAccount, ErrInvalidRef, ErrInvalidQuery, ErrAccountRequired}

// toolError wraps an error of the use cases for the core: the model's
// mistakes are invalid arguments, the rest a failure told by its sentinel.
// Either keeps the error's code (ErrorCode, naming the account), which the
// core gives the interface (command.Result.Error); the model reads the
// text only.
func toolError(tool, account string, err error) error {
	coded := ErrorCode(account, err)
	chain := []error{err}
	if coded != nil {
		chain = []error{coded}
	}
	for _, e := range invalid {
		if !errors.Is(err, e) {
			continue
		}
		text := fmt.Sprintf("%s: %s: %s", tool, command.ErrInvalidArgs, Reason(err))
		return &codedError{text: text, chain: append([]error{command.ErrInvalidArgs}, chain...)}
	}
	text := fmt.Sprintf("%s: %s", tool, Reason(err))
	if coded == nil {
		// No code: the chain, which may carry what a server said, is dropped.
		return errors.New(text)
	}
	return &codedError{text: text, chain: chain}
}

// codedError is a tool's error whose text is what the model reads and
// whose chain holds what the core reads: ErrInvalidArgs, the code.
type codedError struct {
	text  string
	chain []error
}

func (e *codedError) Error() string   { return e.text }
func (e *codedError) Unwrap() []error { return e.chain }

// reasons are the errors whose sentinel text the model may read, never
// the wrapped chain, which may carry what a server said.
var reasons = []error{
	ErrNoAccount, ErrInvalidAccount, ErrScopeMissing, ErrAuthFailed, ErrUnreachable, ErrTLS,
	ErrEventNotFound, ErrEventChanged, ErrReadOnly, ErrInvalidEvent,
	ErrAutomationDenied, ErrAppUnavailable, ErrAppAccountMissing,
	ErrTLSRequired, ErrPathNotAllowed,
	context.DeadlineExceeded, context.Canceled,
}

// errAccountFailed is told for any other failure of an account.
var errAccountFailed = errors.New("calendar: the account failed")

// Reason is the text of a failure the model reads: the whole text of the
// module's own errors, else the sentinel it wraps.
func Reason(err error) string {
	for _, e := range told {
		if errors.Is(err, e) {
			return err.Error()
		}
	}
	for _, e := range reasons {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return errAccountFailed.Error()
}

// output is compact JSON, "<" and ">" left as they are for the model.
func output(tool string, v any) (command.Output, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", tool, err)
	}
	return command.Output{Text: strings.TrimSuffix(b.String(), "\n")}, nil
}
