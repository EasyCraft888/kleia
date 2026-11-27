// Package vcard maps vCard 3.0 and 4.0 cards (RFC 2426, RFC 6350) to the
// contacts of the contacts module and back (ADR 0081, § CardDAV and
// .vcf), over github.com/emersion/go-vcard. The CardDAV and .vcf adapters
// share it.
//
// A card is read into a contacts.Contact; its groups are its CATEGORIES
// (the group id is the category, as written) and the Apple group cards
// that list it as a member (KIND:group with MEMBER in vCard 4.0,
// X-ADDRESSBOOKSERVER-KIND:group with X-ADDRESSBOOKSERVER-MEMBER in the
// vCard 3.0 of iCloud; the group id is the group card's UID). A group card
// is a group, never a contact.
//
// A new card is written in vCard 4.0; an existing card keeps its version,
// and every property a patch does not name (photo, custom fields,
// categories…) is kept as it was. Card contents are never logged.
package vcard

import (
	"slices"
	"strings"

	govcard "github.com/emersion/go-vcard"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// Properties of Apple's group cards in vCard 3.0 (iCloud).
const (
	fieldAppleKind   = "X-ADDRESSBOOKSERVER-KIND"
	fieldAppleMember = "X-ADDRESSBOOKSERVER-MEMBER"
	// paramOmitYear is the year Apple writes in a birthday without one.
	paramOmitYear = "X-APPLE-OMIT-YEAR"
	fieldABLabel  = "X-ABLABEL"
)

// Fields are the properties the mapping reads: what a listing asks of the
// server.
var Fields = []string{
	govcard.FieldVersion, govcard.FieldUID, govcard.FieldKind, govcard.FieldFormattedName, govcard.FieldName,
	govcard.FieldNickname, govcard.FieldOrganization, govcard.FieldTitle, govcard.FieldEmail, govcard.FieldTelephone,
	govcard.FieldAddress, govcard.FieldBirthday, govcard.FieldURL, govcard.FieldNote, govcard.FieldCategories,
	govcard.FieldMember, fieldAppleKind, fieldAppleMember,
}

// Entry is one card of a source, with the id and the version its adapter
// gives it.
type Entry struct {
	ID      contacts.ContactID
	Version string
	Card    govcard.Card
}

// UID is a card's UID, trimmed; empty when it has none.
func UID(card govcard.Card) string {
	return strings.TrimSpace(card.Value(govcard.FieldUID))
}

// IsGroup tells whether a card is a group card (KIND:group, or Apple's
// X-ADDRESSBOOKSERVER-KIND:group).
func IsGroup(card govcard.Card) bool {
	return strings.EqualFold(strings.TrimSpace(card.Value(govcard.FieldKind)), string(govcard.KindGroup)) ||
		strings.EqualFold(strings.TrimSpace(card.Value(fieldAppleKind)), string(govcard.KindGroup))
}

// memberKey is the form a member and a UID are compared in: lowercase,
// without its urn:uuid: prefix.
func memberKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.TrimPrefix(s, "urn:uuid:")
}

// Read is the contacts and the groups of a source's cards: every card but
// the group cards is a contact, its groups its categories and the group
// cards that list it. The groups are sorted by name, then id.
func Read(entries []Entry) ([]contacts.Contact, []contacts.Group) {
	type groupCard struct {
		group   contacts.Group
		members map[string]bool
	}
	var cards []groupCard
	seen := map[string]bool{}
	var groups []contacts.Group
	for _, e := range entries {
		if !IsGroup(e.Card) {
			continue
		}
		uid := UID(e.Card)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		g := groupCard{group: contacts.Group{ID: uid, Name: groupName(e.Card, uid)}, members: map[string]bool{}}
		for _, k := range []string{govcard.FieldMember, fieldAppleMember} {
			for _, m := range e.Card.Values(k) {
				g.members[memberKey(m)] = true
			}
		}
		cards = append(cards, g)
		groups = append(groups, g.group)
	}
	var people []contacts.Contact
	for _, e := range entries {
		if IsGroup(e.Card) {
			continue
		}
		c := Contact(e.Card)
		c.ID, c.Version = e.ID, e.Version
		for _, cat := range c.Groups {
			if !seen[cat] {
				seen[cat] = true
				groups = append(groups, contacts.Group{ID: cat, Name: cat})
			}
		}
		if key := memberKey(UID(e.Card)); key != "" {
			for _, g := range cards {
				if g.members[key] && !slices.Contains(c.Groups, g.group.ID) {
					c.Groups = append(c.Groups, g.group.ID)
				}
			}
		}
		people = append(people, c)
	}
	slices.SortStableFunc(groups, func(a, b contacts.Group) int {
		if c := strings.Compare(contacts.Fold(a.Name), contacts.Fold(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return people, groups
}

func groupName(card govcard.Card, uid string) string {
	if fn := strings.TrimSpace(text(card.Value(govcard.FieldFormattedName))); fn != "" {
		return fn
	}
	if n := card.Get(govcard.FieldName); n != nil {
		if s := strings.TrimSpace(strings.Join(structured(n.Value), " ")); s != "" {
			return s
		}
	}
	return uid
}

// Contact is a card as a contact, without id nor version; its groups are
// its categories only (Read adds the group cards).
func Contact(card govcard.Card) contacts.Contact {
	c := contacts.Contact{
		DisplayName: strings.TrimSpace(text(card.PreferredValue(govcard.FieldFormattedName))),
		Nickname:    strings.TrimSpace(text(card.PreferredValue(govcard.FieldNickname))),
		JobTitle:    strings.TrimSpace(text(card.PreferredValue(govcard.FieldTitle))),
		Notes:       text(strings.Join(card.Values(govcard.FieldNote), "\n")),
	}
	if n := card.Preferred(govcard.FieldName); n != nil {
		parts := structured(n.Value)
		c.FamilyName, c.GivenName = strings.TrimSpace(at(parts, 0)), strings.TrimSpace(at(parts, 1))
	}
	if org := card.Preferred(govcard.FieldOrganization); org != nil {
		c.Organization = strings.TrimSpace(at(structured(org.Value), 0))
	}
	for _, f := range card[govcard.FieldEmail] {
		if v := strings.TrimSpace(strings.TrimPrefix(f.Value, "mailto:")); v != "" {
			c.Emails = append(c.Emails, contacts.Email{Address: v, Label: label(f, false)})
		}
	}
	for _, f := range card[govcard.FieldTelephone] {
		if v := strings.TrimSpace(strings.TrimPrefix(f.Value, "tel:")); v != "" {
			c.Phones = append(c.Phones, contacts.Phone{Number: v, Label: label(f, true)})
		}
	}
	for _, f := range card[govcard.FieldAddress] {
		p := structured(f.Value)
		// The street, then the extended address and the post office box.
		street := strings.Join(nonEmpty(strings.TrimSpace(at(p, 2)), strings.TrimSpace(at(p, 1)), strings.TrimSpace(at(p, 0))), ", ")
		a := contacts.Address{
			Street: street, City: strings.TrimSpace(at(p, 3)), Region: strings.TrimSpace(at(p, 4)),
			PostalCode: strings.TrimSpace(at(p, 5)), Country: strings.TrimSpace(at(p, 6)), Label: label(f, false),
		}
		if a != (contacts.Address{Label: a.Label}) {
			c.Addresses = append(c.Addresses, a)
		}
	}
	if f := card.Get(govcard.FieldBirthday); f != nil {
		c.Birthday = birthday(f)
	}
	for _, u := range card.Values(govcard.FieldURL) {
		// iCloud writes http\://.
		if u = strings.TrimSpace(text(u)); u != "" {
			c.URLs = append(c.URLs, u)
		}
	}
	c.Groups = categories(card)
	return c
}

// categories are a card's CATEGORIES, each once, in their order.
func categories(card govcard.Card) []string {
	var out []string
	for _, f := range card[govcard.FieldCategories] {
		for _, cat := range strings.Split(f.Value, ",") {
			if cat = strings.TrimSpace(text(cat)); cat != "" && !slices.Contains(out, cat) {
				out = append(out, cat)
			}
		}
	}
	return out
}

func nonEmpty(list ...string) []string {
	out := list[:0:0]
	for _, s := range list {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func at(list []string, i int) string {
	if i < len(list) {
		return list[i]
	}
	return ""
}

// structured splits a structured value (N, ADR, ORG) on its unescaped
// semicolons.
func structured(v string) []string {
	var out []string
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\' && i+1 < len(v) && v[i+1] == ';':
			b.WriteByte(';')
			i++
		case v[i] == ';':
			out = append(out, text(b.String()))
			b.Reset()
		default:
			b.WriteByte(v[i])
		}
	}
	return append(out, text(b.String()))
}

// text is a text value with the escapes go-vcard leaves unescaped.
func text(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	return strings.NewReplacer(`\;`, ";", `\N`, "\n", `\:`, ":").Replace(v)
}

// types are the TYPE values of a field, lowercase, each value of a list
// ("home,work") on its own.
func types(f *govcard.Field) []string {
	var out []string
	for _, t := range f.Params[govcard.ParamType] {
		for _, v := range strings.Split(t, ",") {
			if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// label is the label of an email, a phone (phone) or an address.
func label(f *govcard.Field, phone bool) contacts.Label {
	ts := types(f)
	if phone && (slices.Contains(ts, govcard.TypeCell) || slices.Contains(ts, "mobile") || slices.Contains(ts, "iphone")) {
		return contacts.LabelMobile
	}
	switch {
	case slices.Contains(ts, govcard.TypeHome):
		return contacts.LabelHome
	case slices.Contains(ts, govcard.TypeWork):
		return contacts.LabelWork
	}
	return contacts.LabelOther
}

// birthday is a BDAY as the port writes it: YYYY-MM-DD or --MM-DD, the
// year Apple omits dropped; empty when it cannot be read.
func birthday(f *govcard.Field) string {
	v := strings.TrimSpace(f.Value)
	if i := strings.IndexByte(v, 'T'); i >= 0 {
		v = v[:i]
	}
	noYear := strings.HasPrefix(v, "--")
	digits := strings.ReplaceAll(strings.TrimPrefix(v, "--"), "-", "")
	var s string
	switch {
	case noYear && len(digits) == 4:
		s = "--" + digits[:2] + "-" + digits[2:]
	case !noYear && len(digits) == 8:
		if omit := strings.TrimSpace(f.Params.Get(paramOmitYear)); omit != "" && omit == digits[:4] {
			s = "--" + digits[4:6] + "-" + digits[6:]
		} else {
			s = digits[:4] + "-" + digits[4:6] + "-" + digits[6:]
		}
	default:
		return ""
	}
	if _, _, _, err := contacts.ParseBirthday(s); err != nil {
		return ""
	}
	return s
}
