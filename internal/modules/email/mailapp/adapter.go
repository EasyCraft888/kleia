package mailapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
)

// scripts are the scripts of one kind: its app's automation, all on one
// JSON contract, the form of its message ids and of its accounts' ids.
type scripts struct {
	accounts, list, search, get, headers, send Script
	ids                                        ids
	account                                    func(string) bool
}

// kinds are the kinds this package reads and sends through, by account
// kind.
var kinds = map[string]scripts{
	email.KindAppleMail: {
		accounts: AppleAccounts, list: AppleList, search: AppleSearch,
		get: AppleGet, headers: AppleHeaders, send: AppleSend, ids: appleIDs{},
		account: valid,
	},
	email.KindOutlookClassic: {
		accounts: OutlookAccounts, list: OutlookList, search: OutlookSearch,
		get: OutlookGet, headers: OutlookHeaders, send: OutlookSend, ids: outlookIDs{},
		account: storeID,
	},
}

// app is one account of a mail app: the bridge, the kind's scripts and the
// id of the account in the app.
type app struct {
	b       Bridge
	s       scripts
	account string
	address string
}

func newApp(acc email.Account, b Bridge, kind string) (app, error) {
	s, ok := kinds[kind]
	switch {
	case !ok:
		return app{}, fmt.Errorf("%w: no mail app for the kind %q", email.ErrInvalidAccount, kind)
	case acc.App == nil || acc.App.AccountID == "":
		return app{}, fmt.Errorf("%w: not an account of a mail app", email.ErrInvalidAccount)
	case b == nil:
		return app{}, fmt.Errorf("%w: no automation bridge", email.ErrInvalidAccount)
	}
	return app{b: b, s: s, account: acc.App.AccountID, address: acc.Address}, nil
}

// run runs a script with in, given to the bridge as JSON no larger than
// MaxPayload.
func (a app) run(ctx context.Context, s Script, in, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("mailapp: %w", err)
	}
	if len(payload) > MaxPayload {
		return ErrPayloadTooLarge
	}
	return a.b.Run(ctx, s, json.RawMessage(payload), out) //nolint:wrapcheck // this package's bridge errors
}

// appAccount is an account as the accounts script reports it.
type appAccount struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// accounts are the accounts of the app.
func accounts(ctx context.Context, a app) ([]appAccount, error) {
	var out struct {
		Accounts []appAccount `json:"accounts"`
	}
	if err := a.run(ctx, a.s.accounts, struct{}{}, &out); err != nil {
		return nil, err
	}
	return out.Accounts, nil
}

// check is the connection test of either side: the app answers and holds
// the account. It never sends.
func (a app) check(ctx context.Context) error {
	all, err := accounts(ctx, a)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all, func(x appAccount) bool { return x.ID == a.account }) {
		return ErrAppAccountMissing
	}
	return nil
}

// Mailbox reads one account of a mail app. It only looks.
type Mailbox struct{ app }

var (
	_ email.Mailbox       = (*Mailbox)(nil)
	_ email.LimitedSearch = (*Mailbox)(nil)
)

// New returns the mailbox of an account of a mail app (acc.App set),
// reached through b with the scripts of kind. It runs nothing.
func New(acc email.Account, b Bridge, kind string) (*Mailbox, error) {
	a, err := newApp(acc, b, kind)
	if err != nil {
		return nil, err
	}
	return &Mailbox{a}, nil
}

// Check is the connection test of the reading side.
func (m *Mailbox) Check(ctx context.Context) error { return m.check(ctx) }

// Sender sends from one account of a mail app.
type Sender struct{ app }

var _ email.Sender = (*Sender)(nil)

// NewSender returns the sending side of an account of a mail app. It runs
// nothing.
func NewSender(acc email.Account, b Bridge, kind string) (*Sender, error) {
	a, err := newApp(acc, b, kind)
	if err != nil {
		return nil, err
	}
	return &Sender{a}, nil
}

// Check is the connection test of the sending side. It never sends.
func (s *Sender) Check(ctx context.Context) error { return s.check(ctx) }

// address parses an address as the app gives it, "Name <a@b>" or bare;
// one that does not parse is kept as the address.
func address(s string) email.Address {
	s = strings.TrimSpace(s)
	if a, err := mail.ParseAddress(s); err == nil {
		return email.Address{Name: a.Name, Email: a.Address}
	}
	return email.Address{Email: s}
}

// plainAddress tells whether s is a bare address, local@domain.
func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && strings.Contains(s, "@")
}

// readError classifies a failed read: a message gone is not found, a
// mailbox missing an invalid query naming it.
func readError(err error, mailbox string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("%w: %w", email.ErrMessageNotFound, err)
	case errors.Is(err, ErrMailboxMissing):
		if mailbox == "" {
			mailbox = "inbox"
		}
		return fmt.Errorf("%w: mailbox %q", email.ErrInvalidQuery, mailbox)
	}
	return err
}
