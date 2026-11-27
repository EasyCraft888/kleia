package contacts_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

var helene = contacts.Contact{
	ID: "h", DisplayName: "Hélène Dupré", GivenName: "Hélène", FamilyName: "Dupré", Nickname: "Léna",
	Organization: "Atelier Dupré", JobTitle: "Architecte", Notes: "secret word",
	Emails: []contacts.Email{{Address: "Helene.Dupre@Atelier.test", Label: contacts.LabelWork}},
	Phones: []contacts.Phone{{Number: "06 12 34 56 78", Label: contacts.LabelMobile}, {Number: "+44 20 7946 0958"}},
	Groups: []string{"g1"},
}

func TestMatchText(t *testing.T) {
	for text, want := range map[string]bool{
		"":                  true,
		"helene":            true,
		"HÉLÈNE dupre":      true,
		"lena":              true,
		"atelier":           true,
		"helene.dupre@atel": true,
		"architecte":        false, // the job title is not searched
		"secret":            false, // nor the notes
		"helene martin":     false,
		"06 12 34":          true,
		"+33 6 12":          true,
		"0033 6 12 34":      true,
		"+33 1 40":          false,
		"020 7946":          true,
		"7946-0958":         true,
		"12":                false, // a number needs three digits
		"+33 612":           true,
		"999":               false,
	} {
		if got := contacts.MatchText(helene, text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	for _, c := range []struct {
		number, text string
		want         bool
	}{
		{"01 23 45 67 89", "+33 6 12 3", false}, // the national number starts the number
		{"01 23 45 67 89", "+33 1 23", true},
		{"+33 (0)6 12 34 56 78", "+33 6 12", true}, // the trunk marker is not a digit
		{"+33 (0)6 12 34 56 78", "06 12 34", true},
		{"0033 (0)6 12 34 56 78", "+33 6 12", true},
		{"06 12 34 56 78", "+33 (0)6 12", true},
	} {
		got := contacts.MatchText(contacts.Contact{Phones: []contacts.Phone{{Number: c.number}}}, c.text)
		if got != c.want {
			t.Errorf("%q against %q: %v, want %v", c.text, c.number, got, c.want)
		}
	}
	if contacts.MatchText(contacts.Contact{Phones: []contacts.Phone{{Number: "n/a"}}}, "123") {
		t.Error("a number without digits")
	}
}

func TestSelect(t *testing.T) {
	all := []contacts.Contact{
		{ID: "b", DisplayName: "bob"},
		{ID: "z", Organization: "Zeta"},
		helene,
		{ID: "a", Emails: []contacts.Email{{Address: "anon@x.test"}}},
		{ID: "e", DisplayName: "Émile", Groups: []string{"g1"}},
	}
	page := contacts.Select(all, contacts.Query{}, false)
	var names []string
	for _, c := range page.Contacts {
		names = append(names, contacts.Name(c))
	}
	if strings.Join(names, ",") != "anon@x.test,bob,Émile,Hélène Dupré,Zeta" || page.Truncated {
		t.Errorf("sorted %v %v", names, page.Truncated)
	}
	if page := contacts.Select(all, contacts.Query{Group: "g1", Limit: 1}, false); len(page.Contacts) != 1 || page.Contacts[0].ID != "e" || !page.Truncated {
		t.Errorf("group and limit %+v", page)
	}
	if page := contacts.Select(all, contacts.Query{Text: "zeta"}, true); len(page.Contacts) != 1 || !page.Truncated {
		t.Errorf("capped %+v", page)
	}
	if contacts.Name(contacts.Contact{GivenName: "Ana", FamilyName: "Souza"}) != "Ana Souza" || contacts.Name(contacts.Contact{}) != "" {
		t.Error("name")
	}
}

func TestFoldAndAddresses(t *testing.T) {
	if contacts.Fold("Ça Été") != "ca ete" || contacts.NormalizeAddress("  Ana@X.Test ") != "ana@x.test" {
		t.Error("fold")
	}
	for in, want := range map[string]contacts.Label{"HOME": contacts.LabelHome, "work": contacts.LabelWork, "Mobile": contacts.LabelMobile, "other": contacts.LabelOther, "workFax": contacts.LabelOther, "": contacts.LabelOther} {
		if got := contacts.ParseLabel(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestBirthdays(t *testing.T) {
	for in, want := range map[string][3]int{"1990-05-12": {1990, 5, 12}, "--02-29": {0, 2, 29}} {
		y, m, d, err := contacts.ParseBirthday(in)
		if err != nil || [3]int{y, m, d} != want {
			t.Errorf("%s: %d %d %d %v", in, y, m, d, err)
		}
		if got := contacts.FormatBirthday(y, m, d); got != in {
			t.Errorf("format %s: %s", in, got)
		}
	}
	for _, bad := range []string{"", "1990-02-30", "199005-12", "---05-12", "12/05/1990", "1990-13-01"} {
		if _, _, _, err := contacts.ParseBirthday(bad); !errors.Is(err, contacts.ErrInvalidContact) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if contacts.FormatBirthday(1990, 0, 1) != "" {
		t.Error("no month")
	}
}

func TestPatchApply(t *testing.T) {
	given, empty := "Léa", ""
	emails := []contacts.Email{{Address: "lea@x.test"}}
	urls, phones, addresses := []string{"https://x.test"}, []contacts.Phone{}, []contacts.Address{{City: "Lyon"}}
	p := contacts.Patch{GivenName: &given, Notes: &empty, Emails: &emails, URLs: &urls, Phones: &phones, Addresses: &addresses}
	got := p.Apply(helene)
	if got.GivenName != "Léa" || got.FamilyName != "Dupré" || got.Notes != "" || len(got.Emails) != 1 || got.Emails[0].Address != "lea@x.test" ||
		len(got.Phones) != 0 || got.URLs[0] != "https://x.test" || got.Addresses[0].City != "Lyon" || got.ID != "h" {
		t.Errorf("applied %+v", got)
	}
	if helene.GivenName != "Hélène" || p.Empty() || !(contacts.Patch{}).Empty() {
		t.Error("the original changed, or empty")
	}
	d := contacts.Draft{DisplayName: "X", Birthday: "--01-02", URLs: urls}
	if c := d.Contact(); c.DisplayName != "X" || c.Birthday != "--01-02" || c.ID != "" || len(c.URLs) != 1 {
		t.Errorf("draft %+v", c)
	}
}

func TestRefsAndOpaqueIDs(t *testing.T) {
	id, err := contacts.EncodeID(1, "people/c1", "x:y.z")
	if err != nil {
		t.Fatal(err)
	}
	ref := contacts.Ref("perso", "0123456789abcdef", id)
	acc, stamp, got, err := contacts.ParseRef(ref)
	if err != nil || acc != "perso" || stamp != "0123456789abcdef" || got != id {
		t.Errorf("%s: %s %s %s %v", ref, acc, stamp, got, err)
	}
	parts, err := contacts.DecodeID(got, 1, 2)
	if err != nil || parts[0] != "people/c1" || parts[1] != "x:y.z" {
		t.Errorf("decode %v %v", parts, err)
	}
	if acc, stamp, group, err := contacts.ParseGroupRef(contacts.GroupRef("work", "", "contactGroups/1")); err != nil || acc != "work" || stamp != "" || group != "contactGroups/1" {
		t.Errorf("group ref %s %s %s %v", acc, stamp, group, err)
	}
	for _, bad := range []string{"", "perso", ":x", "perso:", ".s:x"} {
		if _, _, _, err := contacts.ParseRef(bad); !errors.Is(err, contacts.ErrInvalidRef) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, bad := range []contacts.ContactID{"", "!!", contacts.ContactID(strings.Repeat("A", contacts.MaxIDLength+1))} {
		if _, err := contacts.DecodeID(bad, 1, 2); !errors.Is(err, contacts.ErrContactNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := contacts.DecodeID(got, 2, 2); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("another version: %v", err)
	}
	if _, err := contacts.DecodeID(got, 1, 3); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("another count: %v", err)
	}
	empty, _ := contacts.EncodeID(1, "", "x")
	if _, err := contacts.DecodeID(empty, 1, 2); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("an empty part: %v", err)
	}
	if _, err := contacts.EncodeID(1, "a\x00b"); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("NUL: %v", err)
	}
	if _, err := contacts.EncodeID(1, strings.Repeat("x", contacts.MaxIDLength)); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("too long: %v", err)
	}
}

func TestRegisterKindTwicePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	contacts.RegisterKind(contacts.KindGoogle, contacts.Kind{})
}

type book struct{ contacts.ContactBook }

type editor struct{ contacts.ContactEditor }

func TestDepsOpeners(t *testing.T) {
	d := contacts.Deps{
		Open:       map[string]func(contacts.Account) (contacts.ContactBook, error){contacts.KindGoogle: func(contacts.Account) (contacts.ContactBook, error) { return book{}, nil }},
		OpenEditor: map[string]func(contacts.Account) (contacts.ContactEditor, error){contacts.KindGoogle: func(contacts.Account) (contacts.ContactEditor, error) { return editor{}, nil }},
	}
	if b, err := d.OpenBook(contacts.Account{Kind: contacts.KindGoogle}); err != nil || b == nil {
		t.Errorf("book %v", err)
	}
	if e, err := d.Editor(contacts.Account{Kind: contacts.KindGoogle}); err != nil || e == nil {
		t.Errorf("editor %v", err)
	}
	if _, err := d.OpenBook(contacts.Account{Kind: contacts.KindMicrosoft}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no reader %v", err)
	}
	if _, err := d.Editor(contacts.Account{Kind: contacts.KindMicrosoft}); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("no editor %v", err)
	}
	if !contacts.KnownKind(contacts.KindMicrosoft) || contacts.KnownKind("ldap") || !contacts.OAuthKind(contacts.KindGoogle) || contacts.OAuthKind("ldap") {
		t.Error("kinds")
	}
}
