package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// ContactsAccountView is a connected email account in Settings ›
// Contacts (ADR 0081): whether its contacts are on, and why they fail.
type ContactsAccountView struct {
	// MailAccount is the email account's id, which the contacts account
	// takes.
	MailAccount string `json:"mailAccount"`
	Address     string `json:"address"`
	// Kind is the contacts' kind: google (a Gmail account) or microsoft
	// (an Outlook account).
	Kind string `json:"kind"`
	On   bool   `json:"on"`
	// Error tells why the contacts account is disabled.
	Error *ErrorPayload `json:"error,omitempty"`
}

// ContactsService is Settings › Contacts: the contacts of each connected
// Gmail or Outlook account, off by default, turned on with a sign-in of
// their own (ADR 0081). It signs in and saves through the settings, as
// the account forms do (ADR 0028): the email account and its token are
// never written.
//
// It is also the contacts panel (E28-7, contacts_panel.go): the contacts
// of every enabled contacts account, read through contacts.Directory
// outside the security core, as the Emails and Agenda panels read theirs.
type ContactsService struct {
	settings  *SettingsService
	connected func() []contacts.Identity
	directory *contacts.Directory
}

// NewContactsService creates the service on the settings, with the
// connected email accounts connected lists and the directory the panel
// reads.
func NewContactsService(settings *SettingsService, connected func() []contacts.Identity, directory *contacts.Directory) *ContactsService {
	return &ContactsService{settings: settings, connected: connected, directory: directory}
}

func (s *ContactsService) candidates() []linkedCandidate {
	if s.connected == nil {
		return nil
	}
	var out []linkedCandidate
	for _, c := range s.connected() {
		out = append(out, linkedCandidate{MailAccount: c.MailAccount, Address: c.Address, Kind: c.Kind})
	}
	return out
}

func (s *ContactsService) linked() linkedAccounts {
	return linkedAccounts{
		settings: s.settings, module: contacts.Module{}, oauthKind: contacts.OAuthKind,
		unknown: errcode.ContactsUnknownAccount, idTaken: errcode.ContactsAccountIDTaken, mismatch: errcode.ContactsAccountMismatch,
	}
}

// Accounts lists the connected Gmail and Outlook accounts, sorted by id,
// and whether the contacts of each are on. A contacts account turned on
// for another address than the email account's is off, with
// contacts.account_mismatch.
func (s *ContactsService) Accounts(context.Context) []ContactsAccountView {
	out := []ContactsAccountView{}
	for _, v := range s.linked().views(s.candidates()) {
		out = append(out, ContactsAccountView{MailAccount: v.MailAccount, Address: v.Address, Kind: v.Kind, On: v.On, Error: v.Error})
	}
	return out
}

// TurnOn turns the contacts of a connected email account on: a sign-in
// with the contacts scopes only, in the system browser, then the contacts
// account saved, its refresh token in the keychain. Contacts already on
// stay as they are; a contacts account held for another address is
// replaced once the new sign-in succeeds. Closing the section cancels
// ctx, hence the sign-in.
func (s *ContactsService) TurnOn(ctx context.Context, mailAccount string) error {
	return s.linked().turnOn(ctx, s.candidates(), mailAccount)
}

// TurnOff turns the contacts of an email account off: the contacts
// account and its token are deleted; the email account stays.
func (s *ContactsService) TurnOff(ctx context.Context, mailAccount string) error {
	return s.linked().turnOff(ctx, mailAccount)
}
