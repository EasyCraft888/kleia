package wails

import (
	"context"
	"errors"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// The contacts panel (E28-7, ADR 0081 § The contacts panel): the
// contacts of every enabled contacts account, read through
// contacts.Directory outside the security core, read-only. Nothing it
// returns holds a contact's notes; every text is plain, on one line
// (contacts.PlainText).

// ContactsSourceView is an enabled contacts account, as the panel's
// account filter lists it.
type ContactsSourceView struct {
	ID string `json:"id"`
	// Kind is the account's kind: google, microsoft, apple_contacts,
	// outlook_classic, carddav, vcf…
	Kind string `json:"kind"`
	// Address is the address the account signs in as; empty for a kind
	// without one.
	Address string `json:"address"`
}

// ContactItem is a contact as the panel lists it.
type ContactItem struct {
	// Ref is the contact's reference across accounts, which Get takes.
	Ref          string `json:"ref"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	// Email is the contact's first email address.
	Email   string `json:"email"`
	Account string `json:"account"`
}

// ContactGroupItem is a group of an account, as the group filter lists it.
type ContactGroupItem struct {
	// Ref is the group's reference across accounts, which List takes.
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	Account string `json:"account"`
}

// ContactsListPage is a listing of the panel: the contacts sorted by
// name, the groups of the accounts read, the accounts that failed, and
// whether some contacts were left out.
type ContactsListPage struct {
	Contacts  []ContactItem      `json:"contacts"`
	Groups    []ContactGroupItem `json:"groups"`
	Errors    []AccountFailure   `json:"errors"`
	Truncated bool               `json:"truncated"`
}

// ContactLabeled is an email address or a phone number of a contact, and
// its label (home, work, mobile, other).
type ContactLabeled struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ContactAddressView is a postal address of a contact.
type ContactAddressView struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	Region     string `json:"region"`
	PostalCode string `json:"postalCode"`
	Country    string `json:"country"`
	Label      string `json:"label"`
}

// ContactCard is one contact as the panel's card shows it: never its
// notes.
type ContactCard struct {
	Ref          string               `json:"ref"`
	Name         string               `json:"name"`
	Nickname     string               `json:"nickname"`
	Organization string               `json:"organization"`
	JobTitle     string               `json:"jobTitle"`
	Emails       []ContactLabeled     `json:"emails"`
	Phones       []ContactLabeled     `json:"phones"`
	Addresses    []ContactAddressView `json:"addresses"`
	// Birthday is YYYY-MM-DD, or --MM-DD without a year; empty when none.
	Birthday string   `json:"birthday"`
	URLs     []string `json:"urls"`
	// Groups are the names of the contact's groups, else their ids.
	Groups []string `json:"groups"`
	// Account is the contacts account's id, Kind its kind and Address the
	// address it signs in as.
	Account string `json:"account"`
	Kind    string `json:"kind"`
	Address string `json:"address"`
}

// Sources lists the enabled contacts accounts, sorted by id; none turned
// on is contacts.no_account.
func (s *ContactsService) Sources(context.Context) ([]ContactsSourceView, error) {
	if s.directory == nil {
		return nil, fail(contactsError("", contacts.ErrNoAccount))
	}
	all, err := s.directory.Accounts()
	if err != nil {
		return nil, fail(contactsError("", err))
	}
	out := make([]ContactsSourceView, 0, len(all))
	for _, a := range all {
		out = append(out, ContactsSourceView{ID: a.ID, Kind: a.Kind, Address: a.Address})
	}
	return out, nil
}

// List reads the contacts of account (every enabled one when empty), of
// group (a reference from a listing; every contact when empty) and that
// text matches (every contact when empty), at most contacts.MaxList, with
// the groups of the accounts read. An account that fails is reported in
// the page, beside the others' contacts.
func (s *ContactsService) List(ctx context.Context, account, group, text string) (ContactsListPage, error) {
	if s.directory == nil {
		return ContactsListPage{}, fail(contactsError("", contacts.ErrNoAccount))
	}
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	listing, err := s.directory.List(ctx, contacts.ListQuery{
		Account: account, Group: group, Text: text, Limit: contacts.MaxList, Groups: true,
	})
	if err != nil {
		return ContactsListPage{}, fail(contactsError(listedAccount(account, group), err))
	}
	out := ContactsListPage{
		Contacts:  make([]ContactItem, 0, len(listing.Contacts)),
		Groups:    make([]ContactGroupItem, 0, len(listing.Groups)),
		Errors:    make([]AccountFailure, 0, len(listing.Errors)),
		Truncated: listing.Truncated,
	}
	for _, l := range listing.Contacts {
		item := ContactItem{
			Ref: l.Ref(), Name: contacts.PlainText(contacts.Name(l.Contact)),
			Organization: contacts.PlainText(l.Organization), Account: l.Account,
		}
		if len(l.Emails) > 0 {
			item.Email = contacts.PlainText(l.Emails[0].Address)
		}
		out.Contacts = append(out.Contacts, item)
	}
	for _, g := range listing.Groups {
		out.Groups = append(out.Groups, ContactGroupItem{Ref: g.Ref(), Name: groupName(g.Group), Account: g.Account})
	}
	for _, f := range listing.Errors {
		out.Errors = append(out.Errors, AccountFailure{Account: f.Account, Error: *payload(f.Code())})
	}
	return out, nil
}

// Get reads one contact by its reference, with the names of its groups.
// Its groups unread leave their ids; a reference that is not one, or
// whose contact is gone, is contacts.contact_not_found.
func (s *ContactsService) Get(ctx context.Context, ref string) (ContactCard, error) {
	if s.directory == nil {
		return ContactCard{}, fail(contactsError("", contacts.ErrNoAccount))
	}
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	named, _, _, _ := contacts.ParseRef(ref)
	l, err := s.directory.Get(ctx, ref)
	if err != nil {
		return ContactCard{}, fail(contactsError(named, err))
	}
	acc, err := s.directory.Account(l.Account)
	if err != nil {
		return ContactCard{}, fail(contactsError(named, err))
	}
	return card(l, acc, s.groupNames(ctx, l)), nil
}

// groupNames are the names of l's groups by id; nil when the account's
// groups cannot be read.
func (s *ContactsService) groupNames(ctx context.Context, l contacts.Listed) map[string]string {
	if len(l.Groups) == 0 {
		return nil
	}
	groups, err := s.directory.Groups(ctx, l.Account)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(groups))
	for _, g := range groups {
		names[g.ID] = groupName(g.Group)
	}
	return names
}

func card(l contacts.Listed, acc contacts.Account, groups map[string]string) ContactCard {
	c := l.Contact
	out := ContactCard{
		Ref: l.Ref(), Name: contacts.PlainText(contacts.Name(c)), Nickname: contacts.PlainText(c.Nickname),
		Organization: contacts.PlainText(c.Organization), JobTitle: contacts.PlainText(c.JobTitle),
		Emails:    make([]ContactLabeled, 0, len(c.Emails)),
		Phones:    make([]ContactLabeled, 0, len(c.Phones)),
		Addresses: make([]ContactAddressView, 0, len(c.Addresses)),
		Birthday:  contacts.PlainText(c.Birthday),
		URLs:      make([]string, 0, len(c.URLs)),
		Groups:    make([]string, 0, len(c.Groups)),
		Account:   acc.ID, Kind: acc.Kind, Address: acc.Address,
	}
	for _, e := range c.Emails {
		if v := contacts.PlainText(e.Address); v != "" {
			out.Emails = append(out.Emails, ContactLabeled{Value: v, Label: string(contacts.ParseLabel(string(e.Label)))})
		}
	}
	for _, p := range c.Phones {
		if v := contacts.PlainText(p.Number); v != "" {
			out.Phones = append(out.Phones, ContactLabeled{Value: v, Label: string(contacts.ParseLabel(string(p.Label)))})
		}
	}
	for _, a := range c.Addresses {
		v := ContactAddressView{
			Street: contacts.PlainText(a.Street), City: contacts.PlainText(a.City), Region: contacts.PlainText(a.Region),
			PostalCode: contacts.PlainText(a.PostalCode), Country: contacts.PlainText(a.Country),
			Label: string(contacts.ParseLabel(string(a.Label))),
		}
		if v.Street+v.City+v.Region+v.PostalCode+v.Country != "" {
			out.Addresses = append(out.Addresses, v)
		}
	}
	for _, u := range c.URLs {
		if v := contacts.PlainText(u); v != "" {
			out.URLs = append(out.URLs, v)
		}
	}
	for _, id := range c.Groups {
		name := groups[id]
		if name == "" {
			name = contacts.PlainText(id)
		}
		out.Groups = append(out.Groups, name)
	}
	return out
}

// listedAccount is the account a listing names: the group's, else
// account.
func listedAccount(account, group string) string {
	if named, _, _, err := contacts.ParseGroupRef(group); err == nil {
		return named
	}
	return account
}

// groupName is a group's name, else its id, on one line.
func groupName(g contacts.Group) string {
	if name := contacts.PlainText(g.Name); name != "" {
		return name
	}
	return contacts.PlainText(g.ID)
}

// contactsError gives a contacts error its code, naming account; a reference that is not
// one is contacts.contact_not_found; any other error is left to Classify.
func contactsError(account string, err error) error {
	if errors.Is(err, contacts.ErrInvalidRef) {
		return errcode.Wrap(errcode.ContactsContactNotFound, err)
	}
	if coded := contacts.Code(account, err); coded != nil {
		return coded //nolint:wrapcheck // already a coded error: its code is what crosses the boundary
	}
	return err
}
