package contacts

import (
	"context"
	"strings"
)

// ContactBook is the reading side of one account's contacts (ADR 0081).
// Its adapters read only: nothing a ContactBook does changes a contact.
type ContactBook interface {
	// Groups lists the account's groups.
	Groups(ctx context.Context) ([]Group, error)
	// List lists the contacts of q.Group (every contact when empty) that
	// match q.Text (MatchText), at most q.Limit when it is positive. An
	// adapter reads at most MaxRead contacts; beyond, or beyond q.Limit,
	// the page is Truncated (Select).
	List(ctx context.Context, q Query) (Page, error)
	// Get reads one contact. An unknown or stale id is ErrContactNotFound.
	Get(ctx context.Context, id ContactID) (Contact, error)
}

// ContactEditor is the writing side of one account's contacts. version is
// the contact's Version as read: a contact changed since is
// ErrContactChanged, never overwritten.
type ContactEditor interface {
	// Create adds a contact to the account's default address book.
	Create(ctx context.Context, d Draft) (ContactID, error)
	// Update changes the fields p sets (Apply).
	Update(ctx context.Context, id ContactID, p Patch, version string) error
}

// MaxRead bounds the contacts an adapter reads per account per call (ADR
// 0081, § Limits).
const MaxRead = 5000

// Group is a group of an account, as its source calls one: a Google
// contact group of the user, a Graph contact folder…
type Group struct {
	ID, Name string
}

// Query is a listing: a group (every contact when empty), a text (none
// when empty, see MatchText) and a bound (none when 0).
type Query struct {
	Group string
	Text  string
	Limit int
}

// Page is the contacts a listing returns; Truncated tells some were left
// out (Limit, or MaxRead).
type Page struct {
	Contacts  []Contact
	Truncated bool
}

// ContactID is the adapter's opaque id of a contact (EncodeID): base64url,
// version byte first, at most MaxIDLength bytes.
type ContactID string

// Label is the kind of an email, a phone or an address (ADR 0081): a
// closed enum, mapped per provider; anything else is LabelOther.
type Label string

// Labels.
const (
	LabelHome   Label = "home"
	LabelWork   Label = "work"
	LabelMobile Label = "mobile"
	LabelOther  Label = "other"
)

// ParseLabel is the label a provider's type names, ignoring case; any
// other is LabelOther.
func ParseLabel(s string) Label {
	switch l := Label(strings.ToLower(strings.TrimSpace(s))); l {
	case LabelHome, LabelWork, LabelMobile:
		return l
	case LabelOther:
	}
	return LabelOther
}

// Email is an email address of a contact, as the source wrote it
// (NormalizeAddress gives its form for matching).
type Email struct {
	Address string
	Label   Label
}

// Phone is a phone number of a contact, as the source wrote it.
type Phone struct {
	Number string
	Label  Label
}

// Address is a postal address of a contact.
type Address struct {
	Street, City, Region, PostalCode, Country string
	Label                                     Label
}

// Contact is one contact. Everything it holds is third-party content.
type Contact struct {
	ID ContactID
	// Version is the contact's etag, REV or change key: a write checks it.
	Version                string
	DisplayName            string
	GivenName, FamilyName  string
	Nickname               string
	Organization, JobTitle string
	Emails                 []Email
	Phones                 []Phone
	Addresses              []Address
	// Birthday is YYYY-MM-DD, or --MM-DD without a year; empty when none.
	Birthday string
	URLs     []string
	Notes    string // plain text
	// Groups are the ids of its groups.
	Groups []string
}

// Draft is a new contact: a Contact's fields but ID, Version and Groups.
type Draft struct {
	DisplayName            string
	GivenName, FamilyName  string
	Nickname               string
	Organization, JobTitle string
	Emails                 []Email
	Phones                 []Phone
	Addresses              []Address
	Birthday               string
	URLs                   []string
	Notes                  string
}

// Patch is a change to a contact: a field left nil is unchanged; a list
// given replaces the whole list; an empty string clears a text field.
type Patch struct {
	DisplayName            *string
	GivenName, FamilyName  *string
	Nickname               *string
	Organization, JobTitle *string
	Emails                 *[]Email
	Phones                 *[]Phone
	Addresses              *[]Address
	Birthday               *string
	URLs                   *[]string
	Notes                  *string
}

// Contact is the draft as a contact, without id, version or group.
func (d Draft) Contact() Contact {
	return Contact{
		DisplayName: d.DisplayName, GivenName: d.GivenName, FamilyName: d.FamilyName, Nickname: d.Nickname,
		Organization: d.Organization, JobTitle: d.JobTitle,
		Emails: d.Emails, Phones: d.Phones, Addresses: d.Addresses,
		Birthday: d.Birthday, URLs: d.URLs, Notes: d.Notes,
	}
}

// Apply is c with the fields p sets changed.
func (p Patch) Apply(c Contact) Contact {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&c.DisplayName, p.DisplayName)
	set(&c.GivenName, p.GivenName)
	set(&c.FamilyName, p.FamilyName)
	set(&c.Nickname, p.Nickname)
	set(&c.Organization, p.Organization)
	set(&c.JobTitle, p.JobTitle)
	set(&c.Birthday, p.Birthday)
	set(&c.Notes, p.Notes)
	if p.Emails != nil {
		c.Emails = *p.Emails
	}
	if p.Phones != nil {
		c.Phones = *p.Phones
	}
	if p.Addresses != nil {
		c.Addresses = *p.Addresses
	}
	if p.URLs != nil {
		c.URLs = *p.URLs
	}
	return c
}

// Empty tells whether p changes nothing.
func (p Patch) Empty() bool {
	return p == Patch{}
}
