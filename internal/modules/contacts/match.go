package contacts

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// MatchText tells whether a contact matches a search text, the same way
// whatever its source (ADR 0081, § The port):
//
//   - a text of a phone number (digits, at least three, and only "+",
//     spaces, dots, dashes, slashes and parentheses besides) matches a
//     phone number of the contact on its digits only, a national number
//     and its international form alike ("+33 6 12" matches "06 12 34 56
//     78", and "0612" matches "+33 6 12 34 56 78");
//   - any other text matches when every one of its words appears, case and
//     accents ignored, in the contact's names, nickname, organization or
//     email addresses.
//
// An empty text matches every contact.
func MatchText(c Contact, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return true
	}
	if phoneText(text) {
		for _, p := range c.Phones {
			if phoneMatch(p.Number, text) {
				return true
			}
		}
		return false
	}
	words := strings.Fields(Fold(text))
	fields := []string{c.DisplayName, c.GivenName, c.FamilyName, c.Nickname, c.Organization}
	for _, e := range c.Emails {
		fields = append(fields, e.Address)
	}
	haystack := Fold(strings.Join(fields, "\n"))
	for _, w := range words {
		if !strings.Contains(haystack, w) {
			return false
		}
	}
	return true
}

// Fold is s lowercased, its accents dropped: the form MatchText compares.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeAddress is an email address as it is matched (ADR 0081, § The
// contact): trimmed and lowercased. The contact keeps it as the source
// wrote it.
func NormalizeAddress(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

// phoneText tells whether a search text is a phone number.
func phoneText(s string) bool {
	n := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n++
		case strings.ContainsRune("+ .-/()", r):
		default:
			return false
		}
	}
	return n >= 3
}

// digits are the digits of a phone number, and whether it is written in
// its international form ("+33…", "0033…"), whose prefix is dropped. The
// trunk marker "(0)" of an international form ("+33 (0)6 12…") is not a
// digit of the number.
func digits(s string) (string, bool) {
	s = intlForm(s)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(s, "+"):
		return d, true
	case strings.HasPrefix(d, "00"):
		return d[2:], true
	}
	return d, false
}

// intlForm is s trimmed, the trunk marker "(0)" of its international
// form a separator.
func intlForm(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "00") {
		s = strings.ReplaceAll(s, "(0)", " ")
	}
	return s
}

// codeLengths are the lengths the country code of a number in its
// international form may have: that of its first group of digits when a
// separator ends it ("+33 6 12…": 2), else one to three.
func codeLengths(s string) []int {
	s = intlForm(s)
	switch {
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	case strings.HasPrefix(s, "00"):
		s = s[2:]
	}
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n >= 1 && n <= maxCountryCode && n < len(s) {
		return []int{n}
	}
	return []int{1, 2, 3}
}

// maxCountryCode is the longest country calling code; minNational the
// fewest digits of a national number compared.
const (
	maxCountryCode = 3
	minNational    = 3
)

// phoneMatch tells whether the phone number matches the text of a phone
// number on its digits: the text's digits appear in the number's, or, one
// written in its international form and the other not, the national
// number (the trunk "0" of the national form, the country code of the
// international one, of one to three digits, codeLengths) starts it.
func phoneMatch(number, text string) bool {
	nd, nIntl := digits(number)
	td, tIntl := digits(text)
	if td == "" || nd == "" {
		return false
	}
	if strings.Contains(nd, td) {
		return true
	}
	switch {
	case tIntl && !nIntl:
		// "+33 6 12" against "06 12 34 56 78": the number starts with
		// "0" and the text's national digits.
		for _, k := range codeLengths(text) {
			if len(td)-k >= minNational && strings.HasPrefix(nd, "0"+td[k:]) {
				return true
			}
		}
	case !tIntl && nIntl && strings.HasPrefix(td, "0") && len(td)-1 >= minNational:
		// "0612" against "+33 6 12 34 56 78": the national digits right
		// after the number's country code.
		for _, k := range codeLengths(number) {
			if k < len(nd) && strings.HasPrefix(nd[k:], td[1:]) {
				return true
			}
		}
	}
	return false
}

// Select is the page of a listing over the contacts an adapter read: those
// of q.Group (every contact when empty) that match q.Text, sorted by name
// (Fold of Name, then the id), at most q.Limit when it is
// positive. capped tells the adapter stopped at MaxRead: the page is then
// Truncated too.
func Select(all []Contact, q Query, capped bool) Page {
	out := make([]Contact, 0, len(all))
	for _, c := range all {
		if q.Group != "" && !slices.Contains(c.Groups, q.Group) {
			continue
		}
		if MatchText(c, q.Text) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Contact) int {
		if c := strings.Compare(Fold(Name(a)), Fold(Name(b))); c != 0 {
			return c
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	page := Page{Contacts: out, Truncated: capped}
	if q.Limit > 0 && len(out) > q.Limit {
		page.Contacts, page.Truncated = out[:q.Limit], true
	}
	return page
}

// Name is the name a contact is shown with: its display name, else its
// given and family names, else its organization, else its first email
// address.
func Name(c Contact) string {
	if s := strings.TrimSpace(c.DisplayName); s != "" {
		return s
	}
	if s := strings.TrimSpace(c.GivenName + " " + c.FamilyName); s != "" {
		return s
	}
	if s := strings.TrimSpace(c.Organization); s != "" {
		return s
	}
	if len(c.Emails) > 0 {
		return strings.TrimSpace(c.Emails[0].Address)
	}
	return ""
}
