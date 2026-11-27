package wails

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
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
type CalendarService struct {
	settings  *SettingsService
	connected func() []calendar.Identity
}

// NewCalendarService creates the service on the settings, with the
// connected email accounts connected lists.
func NewCalendarService(settings *SettingsService, connected func() []calendar.Identity) *CalendarService {
	return &CalendarService{settings: settings, connected: connected}
}

func (s *CalendarService) candidates() []calendar.Identity {
	if s.connected == nil {
		return nil
	}
	return s.connected()
}

// Accounts lists the connected Gmail and Outlook accounts, sorted by id,
// and whether the calendar of each is on.
func (s *CalendarService) Accounts(context.Context) []CalendarAccountView {
	settings := s.settings.store.Current()
	st := module.Resolve([]module.Module{calendar.Module{}}, settings)[0]
	statuses := map[string]module.AccountStatus{}
	for _, a := range st.Accounts {
		statuses[a.ID] = a
	}
	out := []CalendarAccountView{}
	for _, c := range s.candidates() {
		v := CalendarAccountView{MailAccount: c.MailAccount, Address: c.Address, Kind: c.Kind}
		if a, ok := statuses[c.MailAccount]; ok && a.Kind == c.Kind {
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
// stays as it is. Closing the section cancels ctx, hence the sign-in.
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
	if held, ok := s.settings.store.Current().Modules[calendar.ID].Accounts[mailAccount]; ok {
		if held.Kind == mail.Kind {
			return nil
		}
		return fail(errcode.New(errcode.CalendarAccountIDTaken, "account", mailAccount))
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
