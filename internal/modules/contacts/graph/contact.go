package graph

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/htmltext"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// contact is a contact of Graph, the fields Kleia reads.
type contact struct {
	ETag             string         `json:"@odata.etag"`
	ID               string         `json:"id"`
	ChangeKey        string         `json:"changeKey"`
	DisplayName      string         `json:"displayName"`
	GivenName        string         `json:"givenName"`
	Surname          string         `json:"surname"`
	NickName         string         `json:"nickName"`
	CompanyName      string         `json:"companyName"`
	JobTitle         string         `json:"jobTitle"`
	EmailAddresses   []emailAddress `json:"emailAddresses"`
	BusinessPhones   []string       `json:"businessPhones"`
	HomePhones       []string       `json:"homePhones"`
	MobilePhone      string         `json:"mobilePhone"`
	HomeAddress      *postal        `json:"homeAddress"`
	BusinessAddress  *postal        `json:"businessAddress"`
	OtherAddress     *postal        `json:"otherAddress"`
	Birthday         string         `json:"birthday"`
	BusinessHomePage string         `json:"businessHomePage"`
	PersonalNotes    string         `json:"personalNotes"`
	ParentFolderID   string         `json:"parentFolderId"`
}

type emailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

type postal struct {
	Street          string `json:"street"`
	City            string `json:"city"`
	State           string `json:"state"`
	PostalCode      string `json:"postalCode"`
	CountryOrRegion string `json:"countryOrRegion"`
}

func (p *postal) empty() bool {
	return p == nil || *p == postal{}
}

// noYear is the year Outlook gives a birthday without one.
const noYear = 1604

// htmlRe tells notes Graph gives as HTML.
var htmlRe = regexp.MustCompile(`(?i)<(html|body|div|p|br|span|font|b|i|u|ul|ol|li|table)\b`)

// contact is the Graph contact as the port gives it, in group (none for
// the default folder).
func (e contact) contact(group string) (contacts.Contact, error) {
	id, err := contacts.EncodeID(idVersion, e.ID)
	if err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the port's sentinel
	}
	c := contacts.Contact{
		ID: id, Version: e.ChangeKey,
		DisplayName: e.DisplayName, GivenName: e.GivenName, FamilyName: e.Surname, Nickname: e.NickName,
		Organization: e.CompanyName, JobTitle: e.JobTitle, Notes: e.PersonalNotes,
	}
	if htmlRe.MatchString(c.Notes) {
		c.Notes = htmltext.Text(c.Notes)
	}
	for _, a := range e.EmailAddresses {
		if a.Address != "" {
			c.Emails = append(c.Emails, contacts.Email{Address: a.Address, Label: contacts.LabelOther})
		}
	}
	if e.MobilePhone != "" {
		c.Phones = append(c.Phones, contacts.Phone{Number: e.MobilePhone, Label: contacts.LabelMobile})
	}
	for _, n := range e.BusinessPhones {
		c.Phones = append(c.Phones, contacts.Phone{Number: n, Label: contacts.LabelWork})
	}
	for _, n := range e.HomePhones {
		c.Phones = append(c.Phones, contacts.Phone{Number: n, Label: contacts.LabelHome})
	}
	for _, a := range []struct {
		p     *postal
		label contacts.Label
	}{{e.HomeAddress, contacts.LabelHome}, {e.BusinessAddress, contacts.LabelWork}, {e.OtherAddress, contacts.LabelOther}} {
		if !a.p.empty() {
			c.Addresses = append(c.Addresses, contacts.Address{
				Street: a.p.Street, City: a.p.City, Region: a.p.State, PostalCode: a.p.PostalCode,
				Country: a.p.CountryOrRegion, Label: a.label,
			})
		}
	}
	c.Birthday = birthday(e.Birthday)
	if e.BusinessHomePage != "" {
		c.URLs = []string{e.BusinessHomePage}
	}
	if group != "" {
		c.Groups = []string{group}
	}
	return c, nil
}

// birthday is Graph's birthday, a date and time, as the port writes it.
func birthday(s string) string {
	if len(s) < len("2006-01-02") {
		return ""
	}
	y, errY := strconv.Atoi(s[0:4])
	m, errM := strconv.Atoi(s[5:7])
	d, errD := strconv.Atoi(s[8:10])
	if errY != nil || errM != nil || errD != nil {
		return ""
	}
	if y == noYear {
		y = 0
	}
	return contacts.FormatBirthday(y, m, d)
}

// The field groups Kleia writes.
const (
	fieldNames     = "names"
	fieldNickname  = "nickname"
	fieldWork      = "work"
	fieldEmails    = "emails"
	fieldPhones    = "phones"
	fieldAddresses = "addresses"
	fieldBirthday  = "birthday"
	fieldURLs      = "urls"
	fieldNotes     = "notes"
)

// allFields are every field Kleia writes: those of a new contact.
var allFields = []string{
	fieldNames, fieldNickname, fieldWork, fieldEmails, fieldPhones, fieldAddresses, fieldBirthday, fieldURLs, fieldNotes,
}

// patchFields are the field groups p changes.
func patchFields(p contacts.Patch) []string {
	changed := map[string]bool{
		fieldNames:     p.DisplayName != nil || p.GivenName != nil || p.FamilyName != nil,
		fieldNickname:  p.Nickname != nil,
		fieldWork:      p.Organization != nil || p.JobTitle != nil,
		fieldEmails:    p.Emails != nil,
		fieldPhones:    p.Phones != nil,
		fieldAddresses: p.Addresses != nil,
		fieldBirthday:  p.Birthday != nil,
		fieldURLs:      p.URLs != nil,
		fieldNotes:     p.Notes != nil,
	}
	var out []string
	for _, f := range allFields {
		if changed[f] {
			out = append(out, f)
		}
	}
	return out
}

// fullName is the display name of given and family names.
func fullName(given, family string) string {
	return strings.TrimSpace(strings.TrimSpace(given) + " " + strings.TrimSpace(family))
}

// renamed is c with p applied. Graph keeps the display name it is sent:
// one that was empty or the given and family names read follows them
// when p changes them and not the display name.
func renamed(c contacts.Contact, p contacts.Patch) contacts.Contact {
	next := p.Apply(c)
	display := strings.TrimSpace(c.DisplayName)
	if p.DisplayName == nil && (p.GivenName != nil || p.FamilyName != nil) &&
		(display == "" || display == fullName(c.GivenName, c.FamilyName)) {
		next.DisplayName = fullName(next.GivenName, next.FamilyName)
	}
	return next
}

// maxEmails is the number of addresses a Graph contact keeps.
const maxEmails = 3

// invalid is a contact Graph cannot hold.
func invalid(format string, args ...any) error {
	return fmt.Errorf("graph: %w: %s", contacts.ErrInvalidContact, fmt.Sprintf(format, args...))
}

// contactBody is the JSON written for c, its fields among fields. Graph
// holds three addresses at most, no label on them, one mobile number, one
// postal address per label (home, work, other: a mobile one is other), one
// web page and no birthday without a year: a contact beyond is
// contacts.ErrInvalidContact, never written in part.
func contactBody(c contacts.Contact, fields []string) (map[string]any, error) {
	body := map[string]any{}
	for _, f := range fields {
		switch f {
		case fieldNames:
			body["displayName"], body["givenName"], body["surname"] = c.DisplayName, c.GivenName, c.FamilyName
		case fieldNickname:
			body["nickName"] = c.Nickname
		case fieldWork:
			body["companyName"], body["jobTitle"] = c.Organization, c.JobTitle
		case fieldEmails:
			if len(c.Emails) > maxEmails {
				return nil, invalid("Outlook keeps %d email addresses per contact", maxEmails)
			}
			emails := []emailAddress{}
			for _, e := range c.Emails {
				emails = append(emails, emailAddress{Address: strings.TrimSpace(e.Address)})
			}
			body["emailAddresses"] = emails
		case fieldPhones:
			if err := phonesBody(body, c.Phones); err != nil {
				return nil, err
			}
		case fieldAddresses:
			if err := addressesBody(body, c.Addresses); err != nil {
				return nil, err
			}
		case fieldBirthday:
			if err := birthdayBody(body, c.Birthday); err != nil {
				return nil, err
			}
		case fieldURLs:
			if len(c.URLs) > 1 {
				return nil, invalid("Outlook keeps one web page per contact")
			}
			body["businessHomePage"] = ""
			if len(c.URLs) == 1 {
				body["businessHomePage"] = strings.TrimSpace(c.URLs[0])
			}
		case fieldNotes:
			body["personalNotes"] = c.Notes
		}
	}
	return body, nil
}

// phonesBody writes the phones: work ones as business phones, mobile as
// the mobile phone (one), the others as home phones.
func phonesBody(body map[string]any, phones []contacts.Phone) error {
	business, home, mobile := []string{}, []string{}, ""
	for _, p := range phones {
		n := strings.TrimSpace(p.Number)
		switch p.Label {
		case contacts.LabelWork:
			business = append(business, n)
		case contacts.LabelMobile:
			if mobile != "" {
				return invalid("Outlook keeps one mobile number per contact")
			}
			mobile = n
		case contacts.LabelHome, contacts.LabelOther:
			home = append(home, n)
		default:
			home = append(home, n)
		}
	}
	body["businessPhones"], body["homePhones"], body["mobilePhone"] = business, home, mobile
	return nil
}

// addressesBody writes the postal addresses, one per label.
func addressesBody(body map[string]any, addresses []contacts.Address) error {
	slots := map[string]any{"homeAddress": postal{}, "businessAddress": postal{}, "otherAddress": postal{}}
	taken := map[string]bool{}
	for _, a := range addresses {
		slot := "otherAddress"
		switch a.Label {
		case contacts.LabelHome:
			slot = "homeAddress"
		case contacts.LabelWork:
			slot = "businessAddress"
		case contacts.LabelMobile, contacts.LabelOther:
		}
		if taken[slot] {
			return invalid("Outlook keeps one %s address per contact", strings.TrimSuffix(slot, "Address"))
		}
		taken[slot] = true
		slots[slot] = postal{Street: a.Street, City: a.City, State: a.Region, PostalCode: a.PostalCode, CountryOrRegion: a.Country}
	}
	for k, v := range slots {
		body[k] = v
	}
	return nil
}

// birthdayBody writes the birthday, null to clear it.
func birthdayBody(body map[string]any, s string) error {
	if s == "" {
		body["birthday"] = nil
		return nil
	}
	y, m, d, err := contacts.ParseBirthday(s)
	if err != nil {
		return err //nolint:wrapcheck // the port's sentinel
	}
	if y == 0 {
		return invalid("Outlook keeps no birthday without a year")
	}
	body["birthday"] = fmt.Sprintf("%04d-%02d-%02dT11:59:00Z", y, m, d)
	return nil
}
