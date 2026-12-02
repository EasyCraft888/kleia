package wails

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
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

func (service *CalendarService) candidates() []linkedCandidate {
	if service.connected == nil {
		return nil
	}
	var out []linkedCandidate
	for _, identity := range service.connected() {
		out = append(out, linkedCandidate{MailAccount: identity.MailAccount, Address: identity.Address, Kind: identity.Kind})
	}
	return out
}

func (service *CalendarService) linked() linkedAccounts {
	return linkedAccounts{
		settings: service.settings, module: calendar.Module{}, oauthKind: calendar.OAuthKind,
		unknown: errcode.CalendarUnknownAccount, idTaken: errcode.CalendarAccountIDTaken, mismatch: errcode.CalendarAccountMismatch,
	}
}

// Accounts lists the connected Gmail and Outlook accounts, sorted by id,
// and whether the calendar of each is on. A calendar account turned on
// for another address than the email account's is off, with
// calendar.account_mismatch.
func (service *CalendarService) Accounts(context.Context) []CalendarAccountView {
	out := []CalendarAccountView{}
	for _, view := range service.linked().views(service.candidates()) {
		out = append(out, CalendarAccountView{MailAccount: view.MailAccount, Address: view.Address, Kind: view.Kind, On: view.On, Error: view.Error})
	}
	return out
}

// TurnOn turns the calendar of a connected email account on: a sign-in
// with the calendar scopes only, in the system browser, then the calendar
// account saved, its refresh token in the keychain. A calendar already on
// stays as it is. A calendar account held for another address is replaced
// once the new sign-in succeeds. Closing the section cancels ctx, hence
// the sign-in.
func (service *CalendarService) TurnOn(ctx context.Context, mailAccount string) error {
	return service.linked().turnOn(ctx, service.candidates(), mailAccount)
}

// TurnOff turns the calendar of an email account off: the calendar
// account and its token are deleted; the email account stays. A calendar
// already off, or an account of another kind, is left as it is.
func (service *CalendarService) TurnOff(ctx context.Context, mailAccount string) error {
	return service.linked().turnOff(ctx, mailAccount)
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
func (service *CalendarService) Events(ctx context.Context, from, to string) (CalendarAgendaPage, error) {
	if service.agenda == nil {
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
	page, err := service.agenda.Events(ctx, calendar.AgendaQuery{From: start, To: end})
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
	for _, event := range page.Events {
		name := event.CalendarName
		if name == "" {
			name = event.Calendar
		}
		out.Events = append(out.Events, CalendarEventItem{
			Ref:   event.Ref(),
			Start: calendar.FormatTime(event.Start, event.AllDay, zone), End: calendar.FormatTime(event.End, event.AllDay, zone),
			TimeZone: event.Zone, AllDay: event.AllDay,
			Title: calendar.PlainText(event.Title), Location: calendar.PlainText(event.Location),
			Calendar: calendar.PlainText(name), Account: event.Account, Availability: string(event.Availability),
		})
	}
	for _, failure := range page.Errors {
		out.Errors = append(out.Errors, AccountFailure{Account: failure.Account, Error: *payload(failure.Code())})
	}
	return out, nil
}

// agendaTime is a bound of the window: RFC 3339, or zero when empty.
func agendaTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	instant, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is not an RFC 3339 time", calendar.ErrInvalidQuery, value)
	}
	return instant, nil
}

// calendarError gives a calendar error its code; any other error is left
// to Classify.
func calendarError(err error) error {
	if coded := calendar.ErrorCode("", err); coded != nil {
		return coded //nolint:wrapcheck // already a coded error: its code is what crosses the boundary
	}
	return err
}
