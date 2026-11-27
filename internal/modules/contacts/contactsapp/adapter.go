package contactsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// kind is an app: its scripts and the version byte of its contact ids.
type kind struct {
	idVersion           byte
	groups, people, get Script
	// appAccount: the account names an account of the app (Outlook).
	appAccount bool
}

var kinds = map[string]kind{
	contacts.KindAppleContacts:  {idVersion: 1, groups: AppleGroups, people: ApplePeople, get: AppleGet},
	contacts.KindOutlookClassic: {idVersion: 2, groups: OutlookGroups, people: OutlookPeople, get: OutlookGet, appAccount: true},
}

// AppAccount is the account of a contacts app as its configuration names
// it: the app's id of the account (none for Contacts.app) and its
// address.
type AppAccount struct {
	AppAccount string `json:"appAccount"`
	Address    string `json:"address"`
}

// Adapter reads the contacts of one account of a contacts app.
type Adapter struct {
	b       Bridge
	k       kind
	account string
}

var _ contacts.ContactBook = (*Adapter)(nil)

// New opens the account acc of a contacts app (apple_contacts,
// outlook_classic) through b.
func New(acc contacts.Account, b Bridge) (*Adapter, error) {
	k, ok := kinds[acc.Kind]
	if !ok || b == nil {
		return nil, fmt.Errorf("%w: no contacts app for the kind %q", contacts.ErrInvalidAccount, acc.Kind)
	}
	var cfg AppAccount
	if len(acc.Config) > 0 {
		if err := json.Unmarshal(acc.Config, &cfg); err != nil {
			return nil, fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, err)
		}
	}
	if k.appAccount && cfg.AppAccount == "" {
		return nil, fmt.Errorf("%w: no account of the app", contacts.ErrInvalidAccount)
	}
	return &Adapter{b: b, k: k, account: cfg.AppAccount}, nil
}

// Groups implements contacts.ContactBook.
func (a *Adapter) Groups(ctx context.Context) ([]contacts.Group, error) {
	var out groupsOut
	if err := a.b.Run(ctx, a.k.groups, accountIn{Account: a.account}, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	groups := make([]contacts.Group, 0, len(out.Groups))
	for _, g := range out.Groups {
		if g.ID != "" {
			groups = append(groups, contacts.Group{ID: g.ID, Name: g.Name})
		}
	}
	return groups, nil
}

// List implements contacts.ContactBook: the app reads at most
// contacts.MaxRead contacts of q.Group (every contact when empty), then
// they are selected (contacts.Select).
func (a *Adapter) List(ctx context.Context, q contacts.Query) (contacts.Page, error) {
	var out peopleOut
	if err := a.b.Run(ctx, a.k.people, peopleIn{Account: a.account, Group: q.Group, Max: contacts.MaxRead}, &out); err != nil {
		return contacts.Page{}, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	capped := out.Capped || len(out.People) > contacts.MaxRead
	if len(out.People) > contacts.MaxRead {
		out.People = out.People[:contacts.MaxRead]
	}
	all := make([]contacts.Contact, 0, len(out.People))
	for _, p := range out.People {
		if c, err := a.contact(p); err == nil { // an id that cannot be one is left out
			all = append(all, c)
		}
	}
	return contacts.Select(all, q, capped), nil
}

// Get implements contacts.ContactBook.
func (a *Adapter) Get(ctx context.Context, id contacts.ContactID) (contacts.Contact, error) {
	parts, err := contacts.DecodeID(id, a.k.idVersion, 1)
	if err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the port's sentinel
	}
	var out personOut
	if err := a.b.Run(ctx, a.k.get, getIn{Account: a.account, ID: parts[0]}, &out); err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	if out.Person.ID != parts[0] {
		return contacts.Contact{}, contacts.ErrContactNotFound
	}
	return a.contact(out.Person)
}

// contact is a person the app printed, as the port gives it.
func (a *Adapter) contact(p Person) (contacts.Contact, error) {
	if p.ID == "" {
		return contacts.Contact{}, fmt.Errorf("%w: a contact without id", contacts.ErrInvalidContact)
	}
	id, err := contacts.EncodeID(a.k.idVersion, p.ID)
	if err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the port's sentinel
	}
	c := contacts.Contact{
		ID: id, Version: p.Version,
		DisplayName: strings.TrimSpace(p.DisplayName), GivenName: p.GivenName, FamilyName: p.FamilyName,
		Nickname: p.Nickname, Organization: p.Organization, JobTitle: p.JobTitle,
		Notes: p.Notes,
	}
	for _, e := range p.Emails {
		if addr := strings.TrimSpace(e.Value); strings.Contains(addr, "@") {
			c.Emails = append(c.Emails, contacts.Email{Address: addr, Label: AppLabel(e.Label)})
		}
	}
	for _, ph := range p.Phones {
		if n := strings.TrimSpace(ph.Value); n != "" {
			c.Phones = append(c.Phones, contacts.Phone{Number: n, Label: AppLabel(ph.Label)})
		}
	}
	for _, ad := range p.Addresses {
		addr := contacts.Address{
			Street: ad.Street, City: ad.City, Region: ad.Region, PostalCode: ad.PostalCode, Country: ad.Country,
			Label: AppLabel(ad.Label),
		}
		if strings.TrimSpace(addr.Street+addr.City+addr.Region+addr.PostalCode+addr.Country) != "" {
			c.Addresses = append(c.Addresses, addr)
		}
	}
	for _, u := range p.URLs {
		if u = strings.TrimSpace(u); u != "" {
			c.URLs = append(c.URLs, u)
		}
	}
	if _, _, _, err := contacts.ParseBirthday(p.Birthday); err == nil {
		c.Birthday = p.Birthday
	}
	for _, g := range p.Groups {
		if g != "" {
			c.Groups = append(c.Groups, g)
		}
	}
	return c, nil
}

// AppLabel is the port's label of a label of the app: Contacts writes its
// standard labels "_$!<Home>!$_" (or "home" through its dictionary), and
// "iPhone" or "cell" for a mobile number; anything else is other.
func AppLabel(s string) contacts.Label {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "_$!<"), ">!$_")
	switch strings.ToLower(s) {
	case "iphone", "cell", "mobile", "mobile phone":
		return contacts.LabelMobile
	}
	return contacts.ParseLabel(s)
}
