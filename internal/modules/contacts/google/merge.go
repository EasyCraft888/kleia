package google

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// entry is one entry of a person field as Google gave it, every
// sub-field kept: Google replaces a person field whole, so an update
// sends back what Kleia does not model (a middle name, a department, an
// email's display name, a PO box…).
type entry = map[string]json.RawMessage

// rawPerson are the entries read of the fields an update merges.
type rawPerson struct {
	Names          []entry `json:"names"`
	Nicknames      []entry `json:"nicknames"`
	Organizations  []entry `json:"organizations"`
	EmailAddresses []entry `json:"emailAddresses"`
	PhoneNumbers   []entry `json:"phoneNumbers"`
	Addresses      []entry `json:"addresses"`
}

// setString sets the sub-field key of e to v, or drops it when v is empty.
func setString(e entry, key, v string) {
	if v == "" {
		delete(e, key)
		return
	}
	data, _ := json.Marshal(v) //nolint:errchkjson // a string always marshals
	e[key] = data
}

// stringOf is the sub-field key of e, a string, else "".
func stringOf(e entry, key string) string {
	var s string
	_ = json.Unmarshal(e[key], &s)
	return s
}

// noise are the sub-fields that do not make an entry on their own.
var noise = map[string]bool{"metadata": true, "type": true, "formattedType": true}

// meaningful tells whether e holds a sub-field beyond noise.
func meaningful(e entry) bool {
	for k := range e {
		if !noise[k] {
			return true
		}
	}
	return false
}

// cloneEntries is a copy of entries, each entry copied.
func cloneEntries(entries []entry) []entry {
	out := make([]entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, maps.Clone(e))
	}
	return out
}

// mergePrimary is entries with set applied to the primary entry (else
// the first, else a new one), every other entry kept as read; the primary
// entry is dropped when set leaves nothing meaningful in it.
func mergePrimary(entries []entry, set func(e entry)) []entry {
	out := cloneEntries(entries)
	if len(out) == 0 {
		out = []entry{{}}
	}
	i := primary(len(out), func(i int) bool {
		var m metadata
		_ = json.Unmarshal(out[i]["metadata"], &m)
		return m.Primary
	})
	set(out[i])
	if !meaningful(out[i]) {
		out = append(out[:i], out[i+1:]...)
	}
	return out
}

// mergeNames are the names written for c, of which p changes the names.
// Only the names p sets are sent: a given or family name changed lets
// Google recompute the display name (the unstructured name read is not
// sent back); a display name changed alone lets Google parse it again
// (the structured names read are not sent back). The output-only display
// names are never sent.
func mergeNames(entries []entry, c contacts.Contact, p contacts.Patch) []entry {
	structured := p.GivenName != nil || p.FamilyName != nil
	display := p.DisplayName != nil
	return mergePrimary(entries, func(e entry) {
		delete(e, "displayName")
		delete(e, "displayNameLastFirst")
		delete(e, "unstructuredName")
		if display {
			setString(e, "unstructuredName", c.DisplayName)
		}
		switch {
		case structured:
			setString(e, "givenName", c.GivenName)
			setString(e, "familyName", c.FamilyName)
		case display:
			for _, k := range []string{"givenName", "familyName", "middleName", "honorificPrefix", "honorificSuffix"} {
				delete(e, k)
			}
		}
	})
}

// mergeNicknames are the nicknames written for c: the primary one is c's.
func mergeNicknames(entries []entry, c contacts.Contact) []entry {
	return mergePrimary(entries, func(e entry) { setString(e, "value", c.Nickname) })
}

// mergeOrganizations are the organizations written for c: the name and
// title of the primary one are c's.
func mergeOrganizations(entries []entry, c contacts.Contact) []entry {
	return mergePrimary(entries, func(e entry) {
		setString(e, "name", c.Organization)
		setString(e, "title", c.JobTitle)
	})
}

// mergeList is one entry per value of a list field: the entry read of the
// same value (same(read entry, i) of the i-th value), first come first
// served, else a new one; fill writes the i-th value's modelled
// sub-fields into it. An entry read keeps its type when its label is the
// value's (a custom type stays).
func mergeList(entries []entry, n int, same func(e entry, i int) bool, label func(i int) contacts.Label,
	fill func(e entry, i int), typeOf func(contacts.Label) string,
) []entry {
	used := make([]bool, len(entries))
	out := make([]entry, 0, n)
	for i := range n {
		var e entry
		for j, read := range entries {
			if !used[j] && same(read, i) {
				used[j], e = true, maps.Clone(read)
				break
			}
		}
		if e == nil {
			e = entry{}
		}
		fill(e, i)
		if _, ok := e["type"]; !ok || contacts.ParseLabel(stringOf(e, "type")) != label(i) {
			setString(e, "type", typeOf(label(i)))
			delete(e, "formattedType")
		}
		out = append(out, e)
	}
	return out
}

// mergeEmails are the email addresses written for c.
func mergeEmails(entries []entry, c contacts.Contact) []entry {
	return mergeList(entries, len(c.Emails),
		func(e entry, i int) bool {
			return contacts.NormalizeAddress(stringOf(e, "value")) == contacts.NormalizeAddress(c.Emails[i].Address)
		},
		func(i int) contacts.Label { return c.Emails[i].Label },
		func(e entry, i int) { setString(e, "value", strings.TrimSpace(c.Emails[i].Address)) },
		emailType)
}

// mergePhones are the phone numbers written for c.
func mergePhones(entries []entry, c contacts.Contact) []entry {
	return mergeList(entries, len(c.Phones),
		func(e entry, i int) bool {
			return strings.TrimSpace(stringOf(e, "value")) == strings.TrimSpace(c.Phones[i].Number)
		},
		func(i int) contacts.Label { return c.Phones[i].Label },
		func(e entry, i int) { setString(e, "value", strings.TrimSpace(c.Phones[i].Number)) },
		phoneType)
}

// addressFields are the modelled sub-fields of an address, in the order
// of postalFields.
var addressFields = []string{"streetAddress", "city", "region", "postalCode", "country"}

func postalFields(a contacts.Address) []string {
	return []string{a.Street, a.City, a.Region, a.PostalCode, a.Country}
}

// mergeAddresses are the postal addresses written for c: an address read
// whose modelled sub-fields are all unchanged keeps the others (extended
// address, PO box, country code, formatted value).
func mergeAddresses(entries []entry, c contacts.Contact) []entry {
	return mergeList(entries, len(c.Addresses),
		func(e entry, i int) bool {
			for k, v := range postalFields(c.Addresses[i]) {
				if stringOf(e, addressFields[k]) != v {
					return false
				}
			}
			return true
		},
		func(i int) contacts.Label { return c.Addresses[i].Label },
		func(e entry, i int) {
			for k, v := range postalFields(c.Addresses[i]) {
				setString(e, addressFields[k], v)
			}
		},
		emailType)
}

// updateBody is the body of an update of the person read (raw, decoded
// as current) by p: the fields p changes, those Kleia models merged into
// the entries read, with the etag read.
func updateBody(raw []byte, current person, p contacts.Patch) (map[string]any, []string, error) {
	c, err := current.contact()
	if err != nil {
		return nil, nil, err
	}
	var read rawPerson
	if err := json.Unmarshal(raw, &read); err != nil {
		return nil, nil, err //nolint:wrapcheck // the person was just decoded from it
	}
	next := p.Apply(c)
	typed, fields, err := personBody(next, patchFields(p))
	if err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(typed)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // a person always marshals
	}
	var plain map[string]json.RawMessage
	if err := json.Unmarshal(data, &plain); err != nil {
		return nil, nil, err //nolint:wrapcheck // just marshalled
	}
	body := map[string]any{"etag": current.ETag}
	for _, f := range fields {
		var merged []entry
		switch f {
		case fieldNames:
			merged = mergeNames(read.Names, next, p)
		case fieldNicknames:
			merged = mergeNicknames(read.Nicknames, next)
		case fieldOrganizations:
			merged = mergeOrganizations(read.Organizations, next)
		case fieldEmails:
			merged = mergeEmails(read.EmailAddresses, next)
		case fieldPhones:
			merged = mergePhones(read.PhoneNumbers, next)
		case fieldAddresses:
			merged = mergeAddresses(read.Addresses, next)
		default:
			if v, ok := plain[f]; ok {
				body[f] = v
			}
			continue
		}
		if len(merged) > 0 {
			body[f] = merged
		}
	}
	return body, fields, nil
}
