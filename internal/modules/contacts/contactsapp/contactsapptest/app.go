// Package contactsapptest is a fake contacts app for the tests: Contacts
// or classic Outlook, as the contactsapp scripts see them. It answers each
// script on its JSON contract, from groups and people held in memory,
// prints its answer as the script does and decodes it with
// contactsapp.Decode, and records every run with its JSON argument. No app
// runs, no Apple event is sent.
//
// As Contacts does, the apple_contacts fake has no accounts and a person
// may be in several groups; as Outlook does, the outlook_classic fake keeps
// its groups (contact folders) per account, and a person in one folder at
// most, none being the default Contacts folder.
package contactsapptest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
)

// Run is one run of a script: its name and the JSON it was given.
type Run struct {
	Script contactsapp.Script
	In     json.RawMessage
}

// Account is an account of Outlook's profile.
type Account struct {
	ID, Name, Address string
}

// Group is a group of the app; Account is the Outlook account that holds
// it (none for Contacts).
type Group struct {
	Account, ID, Name string
}

// Person is a person of the app, as its scripts print it; Account is the
// Outlook account that holds it (none for Contacts).
type Person struct {
	Account string
	contactsapp.Person
}

// App is the fake app.
type App struct {
	mu          sync.Mutex
	kind        string
	denied      bool
	unavailable bool
	slow        bool
	accounts    []Account
	groups      []Group
	people      []Person
	runs        []Run
	next        int
}

var _ contactsapp.Bridge = (*App)(nil)

// New returns an app of the kind (contacts.KindAppleContacts or
// contacts.KindOutlookClassic), empty.
func New(kind string) *App { return &App{kind: kind} }

// AddAccount adds an account to Outlook's profile.
func (a *App) AddAccount(acc Account) { a.set(func() { a.accounts = append(a.accounts, acc) }) }

// RemoveAccount removes the account of that StoreID from Outlook.
func (a *App) RemoveAccount(id string) {
	a.set(func() {
		a.accounts = slices.DeleteFunc(a.accounts, func(acc Account) bool { return acc.ID == id })
	})
}

// AddGroup adds a group.
func (a *App) AddGroup(g Group) { a.set(func() { a.groups = append(a.groups, g) }) }

// AddPerson adds a person, and returns its id (one is made when empty, and
// a version when it has none).
func (a *App) AddPerson(p Person) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.next++
	if p.ID == "" {
		p.ID = a.id()
	}
	if p.Version == "" {
		p.Version = fmt.Sprintf("2026-01-01T00:00:%02d.000Z", a.next%60)
	}
	a.people = append(a.people, p)
	return p.ID
}

// Deny makes the OS (or Outlook's warning) refuse Kleia the control of the
// app.
func (a *App) Deny() { a.set(func() { a.denied = true }) }

// Unavailable makes the app unreachable: not installed, or not starting.
func (a *App) Unavailable() { a.set(func() { a.unavailable = true }) }

// Slow makes the app answer an Apple event after its timeout (-1712).
func (a *App) Slow() { a.set(func() { a.slow = true }) }

func (a *App) set(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f()
}

// Runs are the runs so far, in order.
func (a *App) Runs() []Run {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.runs)
}

func (a *App) id() string {
	if a.kind == contacts.KindOutlookClassic {
		return fmt.Sprintf("00000000C1%06X", a.next)
	}
	return "P" + strconv.Itoa(a.next) + ":ABPerson"
}

// failure is a code the script prints.
type failure string

func (f failure) Error() string { return string(f) }

// Run implements contactsapp.Bridge: in is recorded as JSON, then the
// script answers, as it prints its answer. A context done is the app not
// answering.
func (a *App) Run(ctx context.Context, s contactsapp.Script, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("contactsapptest: %w", err)
	}
	a.mu.Lock()
	a.runs = append(a.runs, Run{Script: s, In: raw})
	data, err := a.answer(s, raw)
	a.mu.Unlock()
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", contacts.ErrUnreachable, ctx.Err())
	}
	var printed []byte
	var f failure
	switch {
	case errors.As(err, &f):
		printed, _ = json.Marshal(map[string]string{"error": string(f)})
	case err != nil:
		return err
	default:
		printed, _ = json.Marshal(map[string]any{"ok": true, "data": data})
	}
	return contactsapp.Decode(printed, out) //nolint:wrapcheck // the bridge's errors
}

// input is the union of what the scripts are given.
type input struct {
	Account string `json:"account"`
	Group   string `json:"group"`
	Max     int    `json:"max"`
	ID      string `json:"id"`
}

func (a *App) answer(s contactsapp.Script, raw json.RawMessage) (any, error) {
	if a.unavailable {
		return nil, failure("app_unavailable")
	}
	if a.denied {
		return nil, failure("automation_denied")
	}
	if a.slow {
		return nil, failure("unreachable")
	}
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, failure("invalid_argument")
	}
	apple := a.kind == contacts.KindAppleContacts
	want := map[contactsapp.Script]bool{
		contactsapp.AppleGroups: apple, contactsapp.ApplePeople: apple, contactsapp.AppleGet: apple,
		contactsapp.OutlookAccounts: !apple, contactsapp.OutlookGroups: !apple,
		contactsapp.OutlookPeople: !apple, contactsapp.OutlookGet: !apple,
	}
	if !want[s] {
		return nil, fmt.Errorf("contactsapptest: the script %s is not one of the %s app", s, a.kind)
	}
	if s == contactsapp.OutlookAccounts {
		return a.accountsOut(), nil
	}
	if !apple && !slices.ContainsFunc(a.accounts, func(acc Account) bool { return acc.ID == in.Account }) {
		return nil, failure("account_missing")
	}
	switch s {
	case contactsapp.AppleGroups, contactsapp.OutlookGroups:
		return a.groupsOut(in.Account), nil
	case contactsapp.ApplePeople, contactsapp.OutlookPeople:
		return a.peopleOut(in)
	default: // the get scripts
		for _, p := range a.people {
			if p.Account == in.Account && p.ID == in.ID && in.ID != "" {
				return map[string]any{"person": printed(p.Person)}, nil
			}
		}
		return nil, failure("not_found")
	}
}

func (a *App) accountsOut() any {
	list := []map[string]any{}
	for _, acc := range a.accounts {
		addresses := []string{}
		if acc.Address != "" {
			addresses = append(addresses, acc.Address)
		}
		list = append(list, map[string]any{"id": acc.ID, "name": acc.Name, "addresses": addresses})
	}
	return map[string]any{"accounts": list}
}

func (a *App) groupsOut(account string) any {
	list := []contactsapp.Group{}
	for _, g := range a.groups {
		if g.Account == account {
			list = append(list, contactsapp.Group{ID: g.ID, Name: g.Name})
		}
	}
	return map[string]any{"groups": list}
}

func (a *App) peopleOut(in input) (any, error) {
	if in.Group != "" && !slices.ContainsFunc(a.groups, func(g Group) bool { return g.Account == in.Account && g.ID == in.Group }) {
		return nil, failure("group_missing")
	}
	limit := in.Max
	if limit <= 0 {
		limit = contacts.MaxRead
	}
	list := []contactsapp.Person{}
	capped := false
	for _, p := range a.people {
		if p.Account != in.Account || (in.Group != "" && !slices.Contains(p.Groups, in.Group)) {
			continue
		}
		if len(list) >= limit {
			capped = true
			break
		}
		list = append(list, printed(p.Person))
	}
	return map[string]any{"people": list, "capped": capped}, nil
}

// printed is a person as a script prints it: its lists never null.
func printed(p contactsapp.Person) contactsapp.Person {
	if p.Emails == nil {
		p.Emails = []contactsapp.Value{}
	}
	if p.Phones == nil {
		p.Phones = []contactsapp.Value{}
	}
	if p.Addresses == nil {
		p.Addresses = []contactsapp.Address{}
	}
	if p.URLs == nil {
		p.URLs = []string{}
	}
	if p.Groups == nil {
		p.Groups = []string{}
	}
	return p
}
