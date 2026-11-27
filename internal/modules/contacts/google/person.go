package google

import (
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/htmltext"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// person is a person of the People API, the fields Kleia reads and
// writes.
type person struct {
	ResourceName   string         `json:"resourceName,omitempty"`
	ETag           string         `json:"etag,omitempty"`
	Names          []name         `json:"names,omitempty"`
	Nicknames      []value        `json:"nicknames,omitempty"`
	Organizations  []organization `json:"organizations,omitempty"`
	EmailAddresses []typedValue   `json:"emailAddresses,omitempty"`
	PhoneNumbers   []typedValue   `json:"phoneNumbers,omitempty"`
	Addresses      []address      `json:"addresses,omitempty"`
	Birthdays      []birthday     `json:"birthdays,omitempty"`
	URLs           []typedValue   `json:"urls,omitempty"`
	Biographies    []biography    `json:"biographies,omitempty"`
	Memberships    []membership   `json:"memberships,omitempty"`
}

type metadata struct {
	Primary bool `json:"primary,omitempty"`
}

type name struct {
	Metadata         *metadata `json:"metadata,omitempty"`
	DisplayName      string    `json:"displayName,omitempty"`
	GivenName        string    `json:"givenName,omitempty"`
	FamilyName       string    `json:"familyName,omitempty"`
	UnstructuredName string    `json:"unstructuredName,omitempty"`
}

type value struct {
	Metadata *metadata `json:"metadata,omitempty"`
	Value    string    `json:"value,omitempty"`
}

type typedValue struct {
	Value string `json:"value,omitempty"`
	Type  string `json:"type,omitempty"`
}

type organization struct {
	Metadata *metadata `json:"metadata,omitempty"`
	Name     string    `json:"name,omitempty"`
	Title    string    `json:"title,omitempty"`
}

type address struct {
	StreetAddress string `json:"streetAddress,omitempty"`
	City          string `json:"city,omitempty"`
	Region        string `json:"region,omitempty"`
	PostalCode    string `json:"postalCode,omitempty"`
	Country       string `json:"country,omitempty"`
	Type          string `json:"type,omitempty"`
}

type date struct {
	Year  int `json:"year,omitempty"`
	Month int `json:"month,omitempty"`
	Day   int `json:"day,omitempty"`
}

type birthday struct {
	Metadata *metadata `json:"metadata,omitempty"`
	Date     *date     `json:"date,omitempty"`
}

type biography struct {
	Metadata    *metadata `json:"metadata,omitempty"`
	Value       string    `json:"value,omitempty"`
	ContentType string    `json:"contentType,omitempty"`
}

type membership struct {
	ContactGroupMembership *struct {
		ContactGroupID string `json:"contactGroupId"`
	} `json:"contactGroupMembership,omitempty"`
}

// systemGroups are the ids of Google's system contact groups: not groups
// of the user.
var systemGroups = map[string]bool{
	"myContacts": true, "starred": true, "friends": true, "family": true, "coworkers": true,
	"chatBuddies": true, "all": true, "blocked": true,
}

// primary is the index of the primary entry of n entries, else the first.
func primary(n int, isPrimary func(i int) bool) int {
	for i := range n {
		if isPrimary(i) {
			return i
		}
	}
	return 0
}

func (m *metadata) primary() bool { return m != nil && m.Primary }

// contact is the person as the port gives it.
func (p person) contact() (contacts.Contact, error) {
	id, err := contacts.EncodeID(idVersion, p.ResourceName)
	if err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the port's sentinel
	}
	c := contacts.Contact{ID: id, Version: p.ETag}
	if len(p.Names) > 0 {
		n := p.Names[primary(len(p.Names), func(i int) bool { return p.Names[i].Metadata.primary() })]
		c.DisplayName, c.GivenName, c.FamilyName = n.DisplayName, n.GivenName, n.FamilyName
		if c.DisplayName == "" {
			c.DisplayName = n.UnstructuredName
		}
	}
	if len(p.Nicknames) > 0 {
		c.Nickname = p.Nicknames[primary(len(p.Nicknames), func(i int) bool { return p.Nicknames[i].Metadata.primary() })].Value
	}
	if len(p.Organizations) > 0 {
		o := p.Organizations[primary(len(p.Organizations), func(i int) bool { return p.Organizations[i].Metadata.primary() })]
		c.Organization, c.JobTitle = o.Name, o.Title
	}
	for _, e := range p.EmailAddresses {
		if e.Value != "" {
			c.Emails = append(c.Emails, contacts.Email{Address: e.Value, Label: contacts.ParseLabel(e.Type)})
		}
	}
	for _, ph := range p.PhoneNumbers {
		if ph.Value != "" {
			c.Phones = append(c.Phones, contacts.Phone{Number: ph.Value, Label: contacts.ParseLabel(ph.Type)})
		}
	}
	for _, a := range p.Addresses {
		c.Addresses = append(c.Addresses, contacts.Address{
			Street: a.StreetAddress, City: a.City, Region: a.Region, PostalCode: a.PostalCode, Country: a.Country,
			Label: contacts.ParseLabel(a.Type),
		})
	}
	for _, b := range p.Birthdays {
		if b.Date != nil {
			if s := contacts.FormatBirthday(b.Date.Year, b.Date.Month, b.Date.Day); s != "" {
				c.Birthday = s
				break
			}
		}
	}
	for _, u := range p.URLs {
		if u.Value != "" {
			c.URLs = append(c.URLs, u.Value)
		}
	}
	if len(p.Biographies) > 0 {
		b := p.Biographies[primary(len(p.Biographies), func(i int) bool { return p.Biographies[i].Metadata.primary() })]
		c.Notes = b.Value
		if b.ContentType == "TEXT_HTML" {
			c.Notes = htmltext.Text(b.Value)
		}
	}
	for _, m := range p.Memberships {
		if g := m.ContactGroupMembership; g != nil && g.ContactGroupID != "" && !systemGroups[g.ContactGroupID] {
			c.Groups = append(c.Groups, g.ContactGroupID)
		}
	}
	return c, nil
}

// The person fields Kleia writes.
const (
	fieldNames         = "names"
	fieldNicknames     = "nicknames"
	fieldOrganizations = "organizations"
	fieldEmails        = "emailAddresses"
	fieldPhones        = "phoneNumbers"
	fieldAddresses     = "addresses"
	fieldBirthdays     = "birthdays"
	fieldURLs          = "urls"
	fieldBiographies   = "biographies"
)

// allFields are every field Kleia writes: those of a new contact.
var allFields = []string{
	fieldNames, fieldNicknames, fieldOrganizations, fieldEmails, fieldPhones, fieldAddresses,
	fieldBirthdays, fieldURLs, fieldBiographies,
}

// patchFields are the person fields p changes, in the order of allFields.
func patchFields(p contacts.Patch) []string {
	changed := map[string]bool{
		fieldNames:         p.DisplayName != nil || p.GivenName != nil || p.FamilyName != nil,
		fieldNicknames:     p.Nickname != nil,
		fieldOrganizations: p.Organization != nil || p.JobTitle != nil,
		fieldEmails:        p.Emails != nil,
		fieldPhones:        p.Phones != nil,
		fieldAddresses:     p.Addresses != nil,
		fieldBirthdays:     p.Birthday != nil,
		fieldURLs:          p.URLs != nil,
		fieldBiographies:   p.Notes != nil,
	}
	var out []string
	for _, f := range allFields {
		if changed[f] {
			out = append(out, f)
		}
	}
	return out
}

// emailType is the type Google takes of an email or an address label:
// home, work or other (an email is not a mobile).
func emailType(l contacts.Label) string {
	if l == contacts.LabelHome || l == contacts.LabelWork {
		return string(l)
	}
	return string(contacts.LabelOther)
}

// phoneType is the type Google takes of a phone label.
func phoneType(l contacts.Label) string {
	return string(contacts.ParseLabel(string(l)))
}

// personBody is the person written for c, its fields among fields, and
// those fields. An empty field is sent empty: Google clears it.
func personBody(c contacts.Contact, fields []string) (person, []string, error) {
	var p person
	for _, f := range fields {
		switch f {
		case fieldNames:
			if c.DisplayName != "" || c.GivenName != "" || c.FamilyName != "" {
				p.Names = []name{{GivenName: c.GivenName, FamilyName: c.FamilyName, UnstructuredName: c.DisplayName}}
			}
		case fieldNicknames:
			if c.Nickname != "" {
				p.Nicknames = []value{{Value: c.Nickname}}
			}
		case fieldOrganizations:
			if c.Organization != "" || c.JobTitle != "" {
				p.Organizations = []organization{{Name: c.Organization, Title: c.JobTitle}}
			}
		case fieldEmails:
			for _, e := range c.Emails {
				p.EmailAddresses = append(p.EmailAddresses, typedValue{Value: strings.TrimSpace(e.Address), Type: emailType(e.Label)})
			}
		case fieldPhones:
			for _, ph := range c.Phones {
				p.PhoneNumbers = append(p.PhoneNumbers, typedValue{Value: strings.TrimSpace(ph.Number), Type: phoneType(ph.Label)})
			}
		case fieldAddresses:
			for _, a := range c.Addresses {
				p.Addresses = append(p.Addresses, address{
					StreetAddress: a.Street, City: a.City, Region: a.Region, PostalCode: a.PostalCode, Country: a.Country,
					Type: emailType(a.Label),
				})
			}
		case fieldBirthdays:
			if c.Birthday != "" {
				y, m, d, err := contacts.ParseBirthday(c.Birthday)
				if err != nil {
					return person{}, nil, err //nolint:wrapcheck // the port's sentinel
				}
				p.Birthdays = []birthday{{Date: &date{Year: y, Month: m, Day: d}}}
			}
		case fieldURLs:
			for _, u := range c.URLs {
				p.URLs = append(p.URLs, typedValue{Value: strings.TrimSpace(u)})
			}
		case fieldBiographies:
			if c.Notes != "" {
				p.Biographies = []biography{{Value: c.Notes, ContentType: "TEXT_PLAIN"}}
			}
		}
	}
	return p, slices.Clone(fields), nil
}
