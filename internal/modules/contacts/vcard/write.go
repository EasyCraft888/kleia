package vcard

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"

	govcard "github.com/emersion/go-vcard"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// ProductID is the PRODID of the cards Kleia creates.
const ProductID = "-//Kleia//Contacts//EN"

// revLayout is the REV timestamp, in UTC.
const revLayout = "20060102T150405Z"

// appleNoYear is the year Apple writes in a vCard 3.0 birthday without
// one, with X-APPLE-OMIT-YEAR.
const appleNoYear = "1604"

// NewCard is a draft as a new vCard 4.0 card of uid. A draft without any
// name, organization nor email address is contacts.ErrInvalidContact: a
// card needs an FN.
func NewCard(d contacts.Draft, uid string, now time.Time) (govcard.Card, error) {
	card := govcard.Card{}
	card.SetValue(govcard.FieldVersion, "4.0")
	card.SetValue(govcard.FieldUID, uid)
	card.SetValue(govcard.FieldProductID, ProductID)
	if err := write(card, d.Contact(), allFields, now); err != nil {
		return nil, err
	}
	return card, nil
}

// Update changes the properties of card that p sets, keeping its version
// and every other property; REV is set to now. An invalid birthday, or a
// card left without a name, is contacts.ErrInvalidContact and card is
// then unchanged.
func Update(card govcard.Card, p contacts.Patch, now time.Time) error {
	if card.Get(govcard.FieldVersion) == nil {
		card.SetValue(govcard.FieldVersion, "3.0")
	}
	fields := patched(p)
	c := p.Apply(Contact(card))
	work := clone(card)
	if err := write(work, c, fields, now); err != nil {
		return err
	}
	for k := range card {
		delete(card, k)
	}
	for k, v := range work {
		card[k] = v
	}
	return nil
}

// Edit is the card raw holds, the fields of p changed in it as Update
// changes them, written back: every property the patch leaves as it was
// is kept as its lines were, byte for byte, so that the escapes go-vcard
// does not read (\; and \: of iCloud) and the lists it would escape
// (CATEGORIES:a,b) are never rewritten; only the properties the patch
// changed are encoded again. The errors are Update's;
// contacts.ErrInvalidContact also for raw holding no card.
func Edit(raw []byte, p contacts.Patch, now time.Time) ([]byte, error) {
	card, err := govcard.NewDecoder(bytes.NewReader(raw)).Decode()
	if err != nil || len(card) == 0 {
		return nil, fmt.Errorf("%w: the card cannot be read", contacts.ErrInvalidContact)
	}
	before := clone(card)
	if err := Update(card, p, now); err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for k := range before {
		if !sameFields(before[k], card[k]) {
			changed[strings.ToUpper(k)] = true
		}
	}
	for k := range card {
		if !sameFields(before[k], card[k]) {
			changed[strings.ToUpper(k)] = true
		}
	}
	sub := govcard.Card{govcard.FieldVersion: card[govcard.FieldVersion]}
	for k, fields := range card {
		if changed[strings.ToUpper(k)] {
			sub[k] = fields
		}
	}
	var enc bytes.Buffer
	if err := govcard.NewEncoder(&enc).Encode(sub); err != nil {
		return nil, fmt.Errorf("%w: %w", contacts.ErrInvalidContact, err)
	}
	var version, props []string
	for _, l := range strings.Split(strings.TrimSuffix(enc.String(), "\r\n"), "\r\n") {
		switch propertyName(l) {
		case "BEGIN", "END":
		case govcard.FieldVersion:
			if changed[govcard.FieldVersion] {
				version = append(version, l)
			}
		default:
			props = append(props, l)
		}
	}
	return splice(raw, changed, version, props), nil
}

// sameFields tells whether a property kept its fields, the very same.
func sameFields(a, b []*govcard.Field) bool {
	return slices.Equal(a, b)
}

// splice is the lines of the first card of raw without the properties of
// changed, the version lines after its BEGIN and props before its END;
// every other line as it was, folded as it was, in CRLF.
func splice(raw []byte, changed map[string]bool, version, props []string) []byte {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	var out []string
	in, done, drop := false, false, false
	for _, l := range lines {
		if len(l) > 0 && (l[0] == ' ' || l[0] == '\t') {
			// A folded line goes with its property.
			if !drop {
				out = append(out, l)
			}
			continue
		}
		drop = false
		name := propertyName(l)
		switch {
		case !in && !done && name == "BEGIN":
			in = true
			out = append(out, l)
			out = append(out, version...)
			continue
		case in && name == "END":
			in, done = false, true
			out = append(out, props...)
		case in && changed[name]:
			drop = true
			continue
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, "\r\n") + "\r\n")
}

// propertyName is the name of a content line, its group dropped,
// uppercase.
func propertyName(line string) string {
	end := strings.IndexAny(line, ";:")
	if end < 0 {
		end = len(line)
	}
	name := line[:end]
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		name = name[dot+1:]
	}
	return strings.ToUpper(strings.TrimSpace(name))
}

func clone(card govcard.Card) govcard.Card {
	out := make(govcard.Card, len(card))
	for k, fields := range card {
		out[k] = append([]*govcard.Field(nil), fields...)
	}
	return out
}

// field is a part of a contact a write may set.
type field int

const (
	fieldFN field = 1 << iota
	fieldN
	fieldNickname
	fieldOrg
	fieldTitle
	fieldEmails
	fieldPhones
	fieldAddresses
	fieldBirthday
	fieldURLs
	fieldNotes

	allFields = fieldFN | fieldN | fieldNickname | fieldOrg | fieldTitle | fieldEmails | fieldPhones |
		fieldAddresses | fieldBirthday | fieldURLs | fieldNotes
)

// patched are the parts p sets.
func patched(p contacts.Patch) field {
	var f field
	set := func(ok bool, v field) {
		if ok {
			f |= v
		}
	}
	set(p.DisplayName != nil, fieldFN)
	set(p.GivenName != nil || p.FamilyName != nil, fieldN)
	set(p.Nickname != nil, fieldNickname)
	set(p.Organization != nil, fieldOrg)
	set(p.JobTitle != nil, fieldTitle)
	set(p.Emails != nil, fieldEmails)
	set(p.Phones != nil, fieldPhones)
	set(p.Addresses != nil, fieldAddresses)
	set(p.Birthday != nil, fieldBirthday)
	set(p.URLs != nil, fieldURLs)
	set(p.Notes != nil, fieldNotes)
	return f
}

// write sets the parts fields of card from c.
func write(card govcard.Card, c contacts.Contact, fields field, now time.Time) error {
	v4 := strings.HasPrefix(card.Value(govcard.FieldVersion), "4")
	if fields&fieldBirthday != 0 {
		if err := setBirthday(card, c.Birthday, v4); err != nil {
			return err
		}
	}
	if fields&fieldN != 0 {
		name := &govcard.Name{}
		if n := card.Preferred(govcard.FieldName); n != nil {
			parts := structured(n.Value)
			name.AdditionalName, name.HonorificPrefix, name.HonorificSuffix = component(at(parts, 2)), component(at(parts, 3)), component(at(parts, 4))
			name.Field = &govcard.Field{Params: n.Params, Group: n.Group}
		}
		name.FamilyName, name.GivenName = component(c.FamilyName), component(c.GivenName)
		card.SetName(name)
	}
	setText(card, fields&fieldNickname != 0, govcard.FieldNickname, c.Nickname)
	setText(card, fields&fieldTitle != 0, govcard.FieldTitle, c.JobTitle)
	setText(card, fields&fieldNotes != 0, govcard.FieldNote, c.Notes)
	if fields&fieldOrg != 0 {
		setOrganization(card, c.Organization)
	}
	if fields&fieldEmails != 0 {
		delete(card, govcard.FieldEmail)
		for _, e := range c.Emails {
			if a := strings.TrimSpace(e.Address); a != "" {
				card.Add(govcard.FieldEmail, labelled(a, e.Label, false))
			}
		}
	}
	if fields&fieldPhones != 0 {
		delete(card, govcard.FieldTelephone)
		for _, p := range c.Phones {
			if n := strings.TrimSpace(p.Number); n != "" {
				card.Add(govcard.FieldTelephone, labelled(n, p.Label, true))
			}
		}
	}
	if fields&fieldAddresses != 0 {
		delete(card, govcard.FieldAddress)
		for _, a := range c.Addresses {
			adr := &govcard.Address{
				Field:         labelled("", a.Label, false),
				StreetAddress: component(a.Street), Locality: component(a.City), Region: component(a.Region),
				PostalCode: component(a.PostalCode), Country: component(a.Country),
			}
			card.AddAddress(adr)
		}
	}
	if fields&fieldURLs != 0 {
		delete(card, govcard.FieldURL)
		for _, u := range c.URLs {
			if u = strings.TrimSpace(u); u != "" {
				card.AddValue(govcard.FieldURL, u)
			}
		}
	}
	if fields&fieldFN != 0 || strings.TrimSpace(card.Value(govcard.FieldFormattedName)) == "" {
		fn := strings.TrimSpace(c.DisplayName)
		if fn == "" {
			fn = contacts.Name(c)
		}
		if fn == "" {
			return fmt.Errorf("%w: the contact has no name, organization nor email address", contacts.ErrInvalidContact)
		}
		card.SetValue(govcard.FieldFormattedName, fn)
	}
	dropOrphanLabels(card)
	card.SetValue(govcard.FieldRevision, now.UTC().Format(revLayout))
	return nil
}

// component is a part of a structured value: its semicolons, which the
// encoder cannot escape, become commas.
func component(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), ";", ",")
}

// setText sets, or removes when v is empty, a text property.
func setText(card govcard.Card, ok bool, name, v string) {
	if !ok {
		return
	}
	if v = strings.TrimSpace(v); v == "" {
		delete(card, name)
		return
	}
	card.SetValue(name, v)
}

// setOrganization sets the organization's name, keeping its units.
func setOrganization(card govcard.Card, org string) {
	org = component(org)
	if org == "" {
		delete(card, govcard.FieldOrganization)
		return
	}
	f := &govcard.Field{Value: org}
	if old := card.Preferred(govcard.FieldOrganization); old != nil {
		parts := structured(old.Value)
		for _, unit := range parts[1:] {
			f.Value += ";" + component(unit)
		}
		f.Params, f.Group = old.Params, old.Group
	}
	card.Set(govcard.FieldOrganization, f)
}

// labelled is a field of value v of label l.
func labelled(v string, l contacts.Label, phone bool) *govcard.Field {
	f := &govcard.Field{Value: v, Params: govcard.Params{}}
	switch {
	case l == contacts.LabelHome:
		f.Params.Set(govcard.ParamType, govcard.TypeHome)
	case l == contacts.LabelWork:
		f.Params.Set(govcard.ParamType, govcard.TypeWork)
	case l == contacts.LabelMobile && phone:
		f.Params.Set(govcard.ParamType, govcard.TypeCell)
	}
	return f
}

// setBirthday writes a birthday of the port: vCard 4.0 basic format
// (19850412, --0412); vCard 3.0 extended (1985-04-12), a birthday without
// a year as Apple writes one (1604-04-12, X-APPLE-OMIT-YEAR=1604).
func setBirthday(card govcard.Card, s string, v4 bool) error {
	if s = strings.TrimSpace(s); s == "" {
		delete(card, govcard.FieldBirthday)
		return nil
	}
	year, month, day, err := contacts.ParseBirthday(s)
	if err != nil {
		return err //nolint:wrapcheck // the port's error
	}
	f := &govcard.Field{Params: govcard.Params{}}
	switch {
	case v4 && year == 0:
		f.Value = fmt.Sprintf("--%02d%02d", month, day)
	case v4:
		f.Value = fmt.Sprintf("%04d%02d%02d", year, month, day)
	case year == 0:
		f.Value = fmt.Sprintf("%s-%02d-%02d", appleNoYear, month, day)
		f.Params.Set(paramOmitYear, appleNoYear)
	default:
		f.Value = fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	}
	card.Set(govcard.FieldBirthday, f)
	return nil
}

// dropOrphanLabels removes the Apple labels (item1.X-ABLabel) of a group
// whose property was replaced.
func dropOrphanLabels(card govcard.Card) {
	labels := card[fieldABLabel]
	if len(labels) == 0 {
		return
	}
	used := map[string]bool{}
	for k, fields := range card {
		if k == fieldABLabel {
			continue
		}
		for _, f := range fields {
			if f.Group != "" {
				used[strings.ToLower(f.Group)] = true
			}
		}
	}
	kept := labels[:0:0]
	for _, l := range labels {
		if l.Group == "" || used[strings.ToLower(l.Group)] {
			kept = append(kept, l)
		}
	}
	if len(kept) == 0 {
		delete(card, fieldABLabel)
		return
	}
	card[fieldABLabel] = kept
}
