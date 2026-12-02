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
func (service *ContactsService) Sources(context.Context) ([]ContactsSourceView, error) {
	if service.directory == nil {
		return nil, fail(contactsError("", contacts.ErrNoAccount))
	}
	all, err := service.directory.Accounts()
	if err != nil {
		return nil, fail(contactsError("", err))
	}
	out := make([]ContactsSourceView, 0, len(all))
	for _, account := range all {
		out = append(out, ContactsSourceView{ID: account.ID, Kind: account.Kind, Address: account.Address})
	}
	return out, nil
}

// List reads the contacts of account (every enabled one when empty), of
// group (a reference from a listing; every contact when empty) and that
// text matches (every contact when empty), at most contacts.MaxList, with
// the groups of the accounts read. An account that fails is reported in
// the page, beside the others' contacts.
func (service *ContactsService) List(ctx context.Context, account, group, text string) (ContactsListPage, error) {
	if service.directory == nil {
		return ContactsListPage{}, fail(contactsError("", contacts.ErrNoAccount))
	}
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	listing, err := service.directory.List(ctx, contacts.ListQuery{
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
	for _, listed := range listing.Contacts {
		item := ContactItem{
			Ref: listed.Ref(), Name: contacts.PlainText(contacts.Name(listed.Contact)),
			Organization: contacts.PlainText(listed.Organization), Account: listed.Account,
		}
		if len(listed.Emails) > 0 {
			item.Email = contacts.PlainText(listed.Emails[0].Address)
		}
		out.Contacts = append(out.Contacts, item)
	}
	for _, group := range listing.Groups {
		out.Groups = append(out.Groups, ContactGroupItem{Ref: group.Ref(), Name: groupName(group.Group), Account: group.Account})
	}
	for _, failure := range listing.Errors {
		out.Errors = append(out.Errors, AccountFailure{Account: failure.Account, Error: *payload(failure.Code())})
	}
	return out, nil
}

// Get reads one contact by its reference, with the names of its groups.
// Its groups unread leave their ids; a reference that is not one, or
// whose contact is gone, is contacts.contact_not_found.
func (service *ContactsService) Get(ctx context.Context, reference string) (ContactCard, error) {
	if service.directory == nil {
		return ContactCard{}, fail(contactsError("", contacts.ErrNoAccount))
	}
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	named, _, _, _ := contacts.ParseRef(reference)
	listed, err := service.directory.Get(ctx, reference)
	if err != nil {
		return ContactCard{}, fail(contactsError(named, err))
	}
	account, err := service.directory.Account(listed.Account)
	if err != nil {
		return ContactCard{}, fail(contactsError(named, err))
	}
	return card(listed, account, service.groupNames(ctx, listed)), nil
}

// groupNames are the names of listed's groups by id; nil when the account's
// groups cannot be read.
func (service *ContactsService) groupNames(ctx context.Context, listed contacts.Listed) map[string]string {
	if len(listed.Groups) == 0 {
		return nil
	}
	groups, err := service.directory.Groups(ctx, listed.Account)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(groups))
	for _, group := range groups {
		names[group.ID] = groupName(group.Group)
	}
	return names
}

func card(listed contacts.Listed, account contacts.Account, groups map[string]string) ContactCard {
	contact := listed.Contact
	out := ContactCard{
		Ref: listed.Ref(), Name: contacts.PlainText(contacts.Name(contact)), Nickname: contacts.PlainText(contact.Nickname),
		Organization: contacts.PlainText(contact.Organization), JobTitle: contacts.PlainText(contact.JobTitle),
		Emails:    make([]ContactLabeled, 0, len(contact.Emails)),
		Phones:    make([]ContactLabeled, 0, len(contact.Phones)),
		Addresses: make([]ContactAddressView, 0, len(contact.Addresses)),
		Birthday:  contacts.PlainText(contact.Birthday),
		URLs:      make([]string, 0, len(contact.URLs)),
		Groups:    make([]string, 0, len(contact.Groups)),
		Account:   account.ID, Kind: account.Kind, Address: account.Address,
	}
	for _, email := range contact.Emails {
		if value := contacts.PlainText(email.Address); value != "" {
			out.Emails = append(out.Emails, ContactLabeled{Value: value, Label: string(contacts.ParseLabel(string(email.Label)))})
		}
	}
	for _, phone := range contact.Phones {
		if value := contacts.PlainText(phone.Number); value != "" {
			out.Phones = append(out.Phones, ContactLabeled{Value: value, Label: string(contacts.ParseLabel(string(phone.Label)))})
		}
	}
	for _, address := range contact.Addresses {
		view := ContactAddressView{
			Street: contacts.PlainText(address.Street), City: contacts.PlainText(address.City), Region: contacts.PlainText(address.Region),
			PostalCode: contacts.PlainText(address.PostalCode), Country: contacts.PlainText(address.Country),
			Label: string(contacts.ParseLabel(string(address.Label))),
		}
		if view.Street+view.City+view.Region+view.PostalCode+view.Country != "" {
			out.Addresses = append(out.Addresses, view)
		}
	}
	for _, link := range contact.URLs {
		if value := contacts.PlainText(link); value != "" {
			out.URLs = append(out.URLs, value)
		}
	}
	for _, id := range contact.Groups {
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
func groupName(group contacts.Group) string {
	if name := contacts.PlainText(group.Name); name != "" {
		return name
	}
	return contacts.PlainText(group.ID)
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
