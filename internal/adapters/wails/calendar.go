package wails

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// CalendarAccountView is a connected email account in Settings ›
// Calendar (ADR 0080): whether its calendar is on, and why it fails.
type CalendarAccountView struct {
	// MailAccount is the email account's id, which the calendar account
	// takes.
	MailAccount string `json:"mailAccount"`
	Address     string `json:"address"`
	// Kind is the calendar's kind: google (a Gmail account) or microsoft
	// (an Outlook account).
	Kind string `json:"kind"`
	On   bool   `json:"on"`
	// Error tells why the calendar account is disabled.
	Error *ErrorPayload `json:"error,omitempty"`
}

// CalendarService is Settings › Calendar: the calendar of each connected
// Gmail or Outlook account, off by default, turned on with a sign-in of
// its own (ADR 0080). It signs in and saves through the settings, as the
// account forms do (ADR 0028): the email account and its token are never
// written.
//
// It is also the agenda panel (E29-7): the events of every enabled
// calendar account, read through calendar.Agenda outside the security
// core, as the Emails panel reads the mail.
type CalendarService struct {
	settings  *SettingsService
	connected func() []calendar.Identity
	agenda    *calendar.Agenda
}

// NewCalendarService creates the service on the settings, with the
// connected email accounts connected lists and the agenda the panel reads.
func NewCalendarService(settings *SettingsService, connected func() []calendar.Identity, agenda *calendar.Agenda) *CalendarService {
	return &CalendarService{settings: settings, connected: connected, agenda: agenda}
}

func (s *CalendarService) candidates() []calendar.Identity {
	if s.connected == nil {
		return nil
	}
	return s.connected()
}

// stale tells whether the calendar account held under the id of mail was
// turned on for another address: an email account deleted and connected
// again, under the same id, for another user. Such a calendar is not
// mail's: it is shown off, account_mismatch, and turning it on signs in
// again (never silently following the new address with the old token).
func stale(held ports.AccountConfig, mail calendar.Identity) bool {
	var c struct {
		Address string `json:"address"`
	}
	_ = json.Unmarshal(held.Config, &c) // an unreadable config is the module's invalid account
	return !strings.EqualFold(strings.TrimSpace(c.Address), strings.TrimSpace(mail.Address))
}

// Accounts lists the connected Gmail and Outlook accounts, sorted by id,
// and whether the calendar of each is on. A calendar account turned on
// for another address than the email account's is off, with
// calendar.account_mismatch.
func (s *CalendarService) Accounts(context.Context) []CalendarAccountView {
	settings := s.settings.store.Current()
	held := settings.Modules[calendar.ID].Accounts
	st := module.Resolve([]module.Module{calendar.Module{}}, settings)[0]
	statuses := map[string]module.AccountStatus{}
	for _, a := range st.Accounts {
		statuses[a.ID] = a
	}
	out := []CalendarAccountView{}
	for _, c := range s.candidates() {
		v := CalendarAccountView{MailAccount: c.MailAccount, Address: c.Address, Kind: c.Kind}
		if a, ok := statuses[c.MailAccount]; ok && a.Kind == c.Kind {
			if stale(held[c.MailAccount], c) {
				v.Error = payload(errcode.New(errcode.CalendarAccountMismatch, "account", c.MailAccount))
				out = append(out, v)
				continue
			}
			v.On = true
			if a.Error != nil {
				v.Error = payload(a.Error)
			}
		}
		out = append(out, v)
	}
	return out
}

// TurnOn turns the calendar of a connected email account on: a sign-in
// with the calendar scopes only, in the system browser, then the calendar
// account saved, its refresh token in the keychain. A calendar already on
// stays as it is. A calendar account held for another address (stale) is
// replaced once the new sign-in succeeds: deleted with its token, then
// saved anew. Closing the section cancels ctx, hence the sign-in.
func (s *CalendarService) TurnOn(ctx context.Context, mailAccount string) error {
	var mail *calendar.Identity
	for _, c := range s.candidates() {
		if c.MailAccount == mailAccount {
			mail = &c
			break
		}
	}
	if mail == nil {
		return fail(errcode.New(errcode.CalendarUnknownAccount, "account", mailAccount))
	}
	held, replace := s.settings.store.Current().Modules[calendar.ID].Accounts[mailAccount]
	if replace {
		if held.Kind != mail.Kind {
			return fail(errcode.New(errcode.CalendarAccountIDTaken, "account", mailAccount))
		}
		if !stale(held, *mail) {
			return nil
		}
	}
	typed := map[string]any{"mailAccount": mailAccount}
	raw, err := json.Marshal(typed)
	if err != nil {
		return fail(err)
	}
	view, err := s.settings.ConnectAccount(ctx, calendar.ID, mailAccount, mail.Kind, raw)
	if err != nil {
		return err
	}
	if len(view.Identities) == 0 {
		return fail(errcode.New(errcode.CalendarAccountMismatch, "account", mailAccount))
	}
	maps.Copy(typed, view.Identities[0].Config)
	raw, err = json.Marshal(typed)
	if err != nil {
		return fail(err)
	}
	if replace {
		if err := s.settings.DeleteAccount(ctx, calendar.ID, mailAccount); err != nil {
			return err
		}
	}
	return s.settings.AddAccount(ctx, calendar.ID, mailAccount, mail.Kind, raw)
}

// TurnOff turns the calendar of an email account off: the calendar
// account and its token are deleted; the email account stays. A calendar
// already off, or an account of another kind, is left as it is.
func (s *CalendarService) TurnOff(ctx context.Context, mailAccount string) error {
	held, ok := s.settings.store.Current().Modules[calendar.ID].Accounts[mailAccount]
	if !ok || !calendar.OAuthKind(held.Kind) {
		return nil
	}
	return s.settings.DeleteAccount(ctx, calendar.ID, mailAccount)
}

// CalendarEventItem is an occurrence as the agenda panel lists it: no
// description, no attendees (ADR 0080, § The agenda panel). Its texts are
// plain, on one line (calendar.PlainText).
type CalendarEventItem struct {
	// Ref is the event's reference across accounts.
	Ref string `json:"ref"`
	// Start and End are RFC 3339 in the user's zone for a timed event,
	// YYYY-MM-DD for an all-day one (End exclusive).
	Start string `json:"start"`
	End   string `json:"end"`
	// TimeZone is the event's own IANA zone, when the source tells it.
	TimeZone string `json:"timeZone"`
	AllDay   bool   `json:"allDay"`
	Title    string `json:"title"`
	Location string `json:"location"`
	// Calendar is the name of the event's calendar, else its id.
	Calendar string `json:"calendar"`
	// Account is the calendar account's id.
	Account      string `json:"account"`
	Availability string `json:"availability"`
}

// CalendarAgendaPage is the agenda: its window, the clock and the user's
// zone it was read with (the panel never reads the browser's), the
// occurrences sorted by start, and the accounts that failed.
type CalendarAgendaPage struct {
	// From and To are the window, RFC 3339 in the user's zone.
	From string `json:"from"`
	To   string `json:"to"`
	Now  string `json:"now"`
	// Zone is the user's IANA zone.
	Zone      string              `json:"zone"`
	Events    []CalendarEventItem `json:"events"`
	Errors    []AccountFailure    `json:"errors"`
	Truncated bool                `json:"truncated"`
}

// Events reads the occurrences of the window [from, to) across the
// enabled calendar accounts. from and to are RFC 3339; an empty from is
// the start of today in the user's zone, an empty to seven days after
// from. An account that fails is reported in the page, beside the others'
// events; no account turned on is calendar.no_account.
func (s *CalendarService) Events(ctx context.Context, from, to string) (CalendarAgendaPage, error) {
	if s.agenda == nil {
		return CalendarAgendaPage{}, fail(calendarError(calendar.ErrNoAccount))
	}
	start, err := agendaTime(from)
	if err != nil {
		return CalendarAgendaPage{}, fail(err)
	}
	end, err := agendaTime(to)
	if err != nil {
		return CalendarAgendaPage{}, fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	page, err := s.agenda.Events(ctx, calendar.AgendaQuery{From: start, To: end})
	if err != nil {
		return CalendarAgendaPage{}, fail(calendarError(err))
	}
	zone := page.Zone
	out := CalendarAgendaPage{
		From: page.From.In(zone).Format(time.RFC3339), To: page.To.In(zone).Format(time.RFC3339),
		Now: page.Now.In(zone).Format(time.RFC3339), Zone: zone.String(),
		Events:    make([]CalendarEventItem, 0, len(page.Events)),
		Errors:    make([]AccountFailure, 0, len(page.Errors)),
		Truncated: page.Truncated,
	}
	for _, e := range page.Events {
		name := e.CalendarName
		if name == "" {
			name = e.Calendar
		}
		out.Events = append(out.Events, CalendarEventItem{
			Ref:   e.Ref(),
			Start: calendar.FormatTime(e.Start, e.AllDay, zone), End: calendar.FormatTime(e.End, e.AllDay, zone),
			TimeZone: e.Zone, AllDay: e.AllDay,
			Title: calendar.PlainText(e.Title), Location: calendar.PlainText(e.Location),
			Calendar: calendar.PlainText(name), Account: e.Account, Availability: string(e.Availability),
		})
	}
	for _, f := range page.Errors {
		out.Errors = append(out.Errors, AccountFailure{Account: f.Account, Error: *payload(f.Code())})
	}
	return out, nil
}

// agendaTime is a bound of the window: RFC 3339, or zero when empty.
func agendaTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is not an RFC 3339 time", calendar.ErrInvalidQuery, s)
	}
	return t, nil
}

// calendarError gives a calendar error its code; any other error is left
// to Classify.
func calendarError(err error) error {
	if coded := calendar.ErrorCode("", err); coded != nil {
		return coded //nolint:wrapcheck // already a coded error: its code is what crosses the boundary
	}
	return err
}
