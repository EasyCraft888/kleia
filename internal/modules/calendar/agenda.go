package calendar

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
)

// Bounds of a read (ADR 0080, § Recurring events).
const (
	// DefaultDays is the length of the default window: the start of today,
	// in the user's zone, to DefaultDays days later.
	DefaultDays = 7
	// MaxDays is the longest window a read spans, in calendar days of the
	// user's zone: a day across a change of offset counts as one.
	MaxDays = 92
	// MaxEvents is the most occurrences a read returns.
	MaxEvents = 200
	// LookupTimeout bounds the one read a write makes before its approval
	// (ADR 0080, § Preparation).
	LookupTimeout = 15 * time.Second
)

// AgendaQuery selects the occurrences Agenda.Events returns.
type AgendaQuery struct {
	// From is inclusive, To exclusive. A zero From is the start of today
	// in the user's zone; a zero To is From plus DefaultDays days.
	From, To time.Time
	// Calendars narrows the read to these calendars, by RefOfCalendar; empty
	// reads every calendar of every account.
	Calendars []string
	// Text keeps the occurrences MatchText matches; empty keeps them all.
	Text string
	// Limit bounds the occurrences, 1 to MaxEvents; 0 is MaxEvents.
	Limit int
}

// Listed is an occurrence as read across accounts.
type Listed struct {
	Account string
	// Stamp is the account's stamp, part of the event's reference.
	Stamp string
	// CalendarName is the name of the event's calendar, when known.
	CalendarName string
	Event
}

// Ref is the event's reference across accounts.
func (l Listed) Ref() string { return Ref(l.Account, l.Stamp, l.ID) }

// SeriesRef is the reference of the event's series; empty when it has
// none.
func (l Listed) SeriesRef() string {
	if l.SeriesID == "" {
		return ""
	}
	return Ref(l.Account, l.Stamp, l.SeriesID)
}

// CalendarRef is the reference of the event's calendar; empty when the
// adapter does not tell it.
func (l Listed) CalendarRef() string {
	if l.Calendar == "" {
		return ""
	}
	return RefOfCalendar(l.Account, l.Calendar)
}

// RefOfCalendar is the reference of a calendar across accounts:
// "<account>:<calendar id>".
func RefOfCalendar(account, calendarID string) string { return account + ":" + calendarID }

// AccountCalendar is one calendar of an account.
type AccountCalendar struct {
	Account string
	Info
}

// Ref is the calendar's reference across accounts.
func (c AccountCalendar) Ref() string { return RefOfCalendar(c.Account, c.ID) }

// AccountError is the failure of one account during a read.
type AccountError struct {
	Account string
	Err     error
}

// Code is the failure's code, naming the account: a calendar code, else
// a deadline (unreachable), a cancellation or an internal error.
func (e AccountError) Code() *errcode.Error {
	if coded := ErrorCode(e.Account, e.Err); coded != nil {
		return coded
	}
	switch {
	case errors.Is(e.Err, context.DeadlineExceeded):
		return errcode.Wrap(errcode.CalendarUnreachable, e.Err, "account", e.Account)
	case errors.Is(e.Err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, e.Err)
	}
	return errcode.Wrap(errcode.Internal, e.Err)
}

// Page is a read across accounts: its window, the clock and the user's
// zone it was read with, the occurrences sorted by start, the calendars
// of the accounts that answered, and the accounts that failed.
type Page struct {
	From, To time.Time
	Now      time.Time
	Zone     *time.Location
	Events   []Listed
	// Calendars are the calendars of the accounts read, in account order.
	Calendars []AccountCalendar
	Errors    []AccountError
	// Truncated: more occurrences than Limit are in the window; Events
	// holds the first Limit.
	Truncated bool
	Limit     int
	asked     int // number of accounts asked
}

// AllFailed tells whether no account asked answered.
func (p Page) AllFailed() bool { return p.asked > 0 && len(p.Errors) == p.asked }

// Agenda reads the occurrences of every enabled calendar account (ADR
// 0080): the read tools and the agenda panel use it.
type Agenda struct {
	d Deps
}

// NewAgenda creates the use case on d.
func NewAgenda(d Deps) *Agenda { return &Agenda{d: d} }

// Now is the clock of the module.
func (a *Agenda) Now() time.Time {
	if a.d.Now == nil {
		return time.Time{}
	}
	return a.d.Now()
}

// Zone is the user's time zone; UTC when none is wired.
func (a *Agenda) Zone() *time.Location {
	if a.d.Zone != nil {
		if z := a.d.Zone(); z != nil {
			return z
		}
	}
	return time.UTC
}

// Window is the window of from and to, completed as AgendaQuery says and
// checked: To after From, at most MaxDays calendar days later in the
// user's zone (a window across a change of offset is not an hour too long).
func (a *Agenda) Window(from, to time.Time) (time.Time, time.Time, error) {
	if from.IsZero() {
		now := a.Now().In(a.Zone())
		from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, a.Zone())
	}
	if to.IsZero() {
		to = from.AddDate(0, 0, DefaultDays)
	}
	switch {
	case !to.After(from):
		return time.Time{}, time.Time{}, fmt.Errorf("%w: the window ends before it starts", ErrInvalidQuery)
	case to.After(from.In(a.Zone()).AddDate(0, 0, MaxDays)):
		return time.Time{}, time.Time{}, fmt.Errorf("%w: a window spans at most %d days", ErrInvalidQuery, MaxDays)
	}
	return from, to, nil
}

// accounts are the enabled accounts of the settings.
func (a *Agenda) accounts() ([]Account, error) {
	if a.d.Settings == nil {
		return nil, ErrNoAccount
	}
	all := Accounts(a.d.Settings())
	if len(all) == 0 {
		return nil, ErrNoAccount
	}
	return all, nil
}

// account is the enabled account named.
func (a *Agenda) account(name string) (Account, error) {
	all, err := a.accounts()
	if err != nil {
		return Account{}, err
	}
	ids := make([]string, 0, len(all))
	for _, acc := range all {
		if acc.ID == name {
			return acc, nil
		}
		ids = append(ids, acc.ID)
	}
	return Account{}, fmt.Errorf("%w %q; the accounts are: %s", ErrUnknownAccount, name, strings.Join(ids, ", "))
}

// resolve is the enabled account an event reference names, its stamp
// checked (ADR 0019), and the event's id in it.
func (a *Agenda) resolve(ref string) (Account, EventID, error) {
	name, stamp, id, err := ParseRef(ref)
	if err != nil {
		return Account{}, "", err
	}
	acc, err := a.account(name)
	if err != nil {
		return Account{}, "", err
	}
	if acc.Stamp != stamp {
		return Account{}, "", fmt.Errorf("%w %q: the reference is from an earlier account of that name", ErrUnknownAccount, name)
	}
	return acc, id, nil
}

// open opens the reading side of an account.
func (a *Agenda) open(acc Account) (Calendar, error) {
	if f := a.d.Available[acc.Kind]; f != nil && !f() {
		return nil, fmt.Errorf("%w: the kind %s is not available on this computer", ErrAppUnavailable, acc.Kind)
	}
	open := a.d.Open[acc.Kind]
	if open == nil {
		return nil, fmt.Errorf("%w: no opener for the kind %s", ErrInvalidAccount, acc.Kind)
	}
	return open(acc)
}

// editor opens the writing side of an account: a kind without one is
// read-only.
func (a *Agenda) editor(acc Account) (Editor, error) { return a.d.Editor(acc) }

// writable tells whether the kind of acc has a writing side, without
// opening it: what a write checks before its approval.
func (a *Agenda) writable(acc Account) bool { return a.d.OpenEditor[acc.Kind] != nil }

// Event reads one event, an occurrence or a series, by its reference.
func (a *Agenda) Event(ctx context.Context, ref string) (Listed, error) {
	acc, id, err := a.resolve(ref)
	if err != nil {
		return Listed{}, err
	}
	cal, err := a.open(acc)
	if err != nil {
		return Listed{}, err
	}
	e, err := cal.Get(ctx, id)
	if err != nil {
		return Listed{}, err //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	return Listed{Account: acc.ID, Stamp: acc.Stamp, Event: e}, nil
}

// Events reads the occurrences of q's window across the enabled accounts,
// in parallel: each account is asked for its calendars, then for the
// occurrences of those q names (all of them when it names none). The
// answers are filtered with MatchText, merged by start and cut to the
// limit. An account that fails is reported in the page, beside the
// others' events; an account none of whose calendars q names is not
// asked.
func (a *Agenda) Events(ctx context.Context, q AgendaQuery) (Page, error) {
	limit := q.Limit
	switch {
	case limit == 0:
		limit = MaxEvents
	case limit < 0 || limit > MaxEvents:
		return Page{}, fmt.Errorf("%w: limit %d not in 1..%d", ErrInvalidQuery, limit, MaxEvents)
	}
	from, to, err := a.Window(q.From, q.To)
	if err != nil {
		return Page{}, err
	}
	all, err := a.accounts()
	if err != nil {
		return Page{}, err
	}
	picked, named, err := pickCalendars(all, q.Calendars)
	if err != nil {
		return Page{}, err
	}
	answers := make([]agendaAnswer, len(picked))
	var wg sync.WaitGroup
	for i, acc := range picked {
		wg.Go(func() {
			answers[i] = a.read(ctx, acc, named[acc.ID], Query{From: from, To: to, Text: q.Text}, limit)
		})
	}
	wg.Wait()
	page := Page{From: from, To: to, Now: a.Now(), Zone: a.Zone(), Limit: limit, Events: []Listed{}, asked: len(picked)}
	for _, ans := range answers {
		if ans.err != nil {
			page.Errors = append(page.Errors, AccountError{Account: ans.account.ID, Err: ans.err})
			continue
		}
		page.Calendars = append(page.Calendars, ans.calendars...)
		page.Events = append(page.Events, ans.events...)
	}
	zone := page.Zone
	slices.SortStableFunc(page.Events, func(x, y Listed) int {
		return cmp.Compare(StartIn(x.Event, zone).UnixNano(), StartIn(y.Event, zone).UnixNano())
	})
	if len(page.Events) > limit {
		page.Events, page.Truncated = page.Events[:limit], true
	}
	return page, nil
}

type agendaAnswer struct {
	account   Account
	calendars []AccountCalendar
	events    []Listed
	err       error
}

// read asks one account: its calendars, then the occurrences of the
// calendars named (all of them when none is). With a text, the adapter is
// asked without a limit, since it may not filter on the text itself;
// without one, for one more than the limit, so the page can tell it was
// cut.
func (a *Agenda) read(ctx context.Context, acc Account, named []string, q Query, limit int) agendaAnswer {
	ans := agendaAnswer{account: acc}
	cal, err := a.open(acc)
	if err != nil {
		ans.err = err
		return ans
	}
	infos, err := cal.Calendars(ctx)
	if err != nil {
		ans.err = err
		return ans
	}
	names := map[string]string{}
	for _, info := range infos {
		names[info.ID] = info.Name
		if len(named) == 0 || slices.Contains(named, info.ID) {
			ans.calendars = append(ans.calendars, AccountCalendar{Account: acc.ID, Info: info})
			q.Calendars = append(q.Calendars, info.ID)
		}
	}
	for _, id := range named {
		if _, ok := names[id]; !ok {
			ans.err = fmt.Errorf("%w: no calendar %q in the account %s", ErrInvalidQuery, id, acc.ID)
			return ans
		}
	}
	if len(q.Calendars) == 0 {
		return ans
	}
	if q.Text == "" {
		q.Limit = limit + 1
	}
	found, err := cal.Events(ctx, q)
	if err != nil {
		ans.err = err
		return ans
	}
	days := localDays(q.From, q.To, a.Zone())
	for _, e := range found {
		if e.AllDay && !days.overlaps(e) {
			continue
		}
		if MatchText(e, q.Text) {
			ans.events = append(ans.events, Listed{Account: acc.ID, Stamp: acc.Stamp, CalendarName: names[e.Calendar], Event: e})
		}
	}
	return ans
}

// dayRange is the dates of a window in the user's zone, as UTC midnights:
// From inclusive, To exclusive.
type dayRange struct{ From, To time.Time }

// localDays is the dates the window [from, to) covers in zone: the date of
// from, to the date of to (the day after, when to is not a midnight).
func localDays(from, to time.Time, zone *time.Location) dayRange {
	date := func(t time.Time) time.Time {
		l := t.In(zone)
		return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	}
	end := date(to)
	if l := to.In(zone); l.Hour() != 0 || l.Minute() != 0 || l.Second() != 0 || l.Nanosecond() != 0 {
		end = end.AddDate(0, 0, 1)
	}
	return dayRange{From: date(from), To: end}
}

// overlaps tells whether the dates of the all-day event e, [start, end),
// meet the range: an adapter compares them as UTC instants, which keeps
// the day before the window east of UTC and the day after it west of UTC.
func (r dayRange) overlaps(e Event) bool {
	start, end := e.Start.UTC(), e.End.UTC()
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	if !end.After(start) {
		end = start.AddDate(0, 0, 1)
	}
	return start.Before(r.To) && end.After(r.From)
}

// pickCalendars narrows the accounts to those the calendar references
// name, with the calendar ids named in each; every account, none named,
// when there is no reference.
func pickCalendars(all []Account, refs []string) ([]Account, map[string][]string, error) {
	if len(refs) == 0 {
		return all, nil, nil
	}
	named := map[string][]string{}
	for _, ref := range refs {
		account, id, ok := strings.Cut(ref, ":")
		if !ok || account == "" || id == "" {
			return nil, nil, fmt.Errorf("%w: %q is not a calendar reference \"<account>:<calendar>\"", ErrInvalidQuery, ref)
		}
		if !slices.ContainsFunc(all, func(a Account) bool { return a.ID == account }) {
			return nil, nil, fmt.Errorf("%w %q", ErrUnknownAccount, account)
		}
		named[account] = append(named[account], id)
	}
	var picked []Account
	for _, a := range all {
		if len(named[a.ID]) > 0 {
			picked = append(picked, a)
		}
	}
	return picked, named, nil
}

// StartIn is when an event starts, as an instant: an all-day event starts
// at midnight of its date in zone.
func StartIn(e Event, zone *time.Location) time.Time {
	if !e.AllDay {
		return e.Start
	}
	d := e.Start.UTC()
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone)
}
