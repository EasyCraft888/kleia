package vcard_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	govcard "github.com/emersion/go-vcard"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/vcard"
)

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

func card(t *testing.T, lines ...string) govcard.Card {
	t.Helper()
	raw := "BEGIN:VCARD\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VCARD\r\n"
	c, err := govcard.NewDecoder(strings.NewReader(raw)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// iCloud writes vCard 3.0, its groups as X-ADDRESSBOOKSERVER cards.
func icloud(t *testing.T) []vcard.Entry {
	t.Helper()
	return []vcard.Entry{
		{ID: "bob", Version: "e1", Card: card(t,
			"VERSION:3.0", "UID:BOB-1", "FN:Bob Martin", "N:Martin;Bob;;;", "NICKNAME:Bobby",
			`ORG:Acme\; Co;Sales`, "TITLE:Buyer",
			"item1.EMAIL;type=INTERNET;type=WORK;type=pref:bob@acme.test", "item1.X-ABLabel:_$!<Work>!$_",
			"EMAIL;TYPE=HOME:bob@home.test", "EMAIL:bob@other.test",
			"TEL;type=CELL;type=VOICE:+33 6 12 34 56 78", "TEL;TYPE=WORK:01 02 03 04 05", "TEL;TYPE=fax:09",
			"ADR;TYPE=HOME:;Apt 4;1 rue de la Paix;Paris;IDF;75002;France",
			"BDAY;X-APPLE-OMIT-YEAR=1604:1604-04-12", "URL:https://bob.test", `NOTE:Met at the fair\nCall back`,
			"CATEGORIES:Clients,Fair 2026", "PHOTO;ENCODING=b;TYPE=JPEG:AAAA")},
		{ID: "ann", Version: "e2", Card: card(t, "VERSION:3.0", "UID:ANN-2", "FN:Ann Lee", "N:Lee;Ann;;;", "BDAY:1985-04-12", "CATEGORIES:Clients")},
		{ID: "family", Version: "e3", Card: card(t,
			"VERSION:3.0", "UID:FAM-3", "FN:Family", "X-ADDRESSBOOKSERVER-KIND:group",
			"X-ADDRESSBOOKSERVER-MEMBER:urn:uuid:bob-1")},
	}
}

func TestReadMapsAVCard3Card(t *testing.T) {
	people, groups := vcard.Read(icloud(t))
	if len(people) != 2 {
		t.Fatalf("people %+v", people)
	}
	bob := people[0]
	want := contacts.Contact{
		ID: "bob", Version: "e1", DisplayName: "Bob Martin", GivenName: "Bob", FamilyName: "Martin", Nickname: "Bobby",
		Organization: "Acme; Co", JobTitle: "Buyer",
		Emails:    []contacts.Email{{Address: "bob@acme.test", Label: contacts.LabelWork}, {Address: "bob@home.test", Label: contacts.LabelHome}, {Address: "bob@other.test", Label: contacts.LabelOther}},
		Phones:    []contacts.Phone{{Number: "+33 6 12 34 56 78", Label: contacts.LabelMobile}, {Number: "01 02 03 04 05", Label: contacts.LabelWork}, {Number: "09", Label: contacts.LabelOther}},
		Addresses: []contacts.Address{{Street: "1 rue de la Paix, Apt 4", City: "Paris", Region: "IDF", PostalCode: "75002", Country: "France", Label: contacts.LabelHome}},
		Birthday:  "--04-12", URLs: []string{"https://bob.test"}, Notes: "Met at the fair\nCall back",
		Groups: []string{"Clients", "Fair 2026", "FAM-3"},
	}
	if !reflect.DeepEqual(bob, want) {
		t.Errorf("bob\n got %+v\nwant %+v", bob, want)
	}
	if people[1].Birthday != "1985-04-12" || !reflect.DeepEqual(people[1].Groups, []string{"Clients"}) {
		t.Errorf("ann %+v", people[1])
	}
	wantGroups := []contacts.Group{{ID: "Clients", Name: "Clients"}, {ID: "Fair 2026", Name: "Fair 2026"}, {ID: "FAM-3", Name: "Family"}}
	if !reflect.DeepEqual(groups, wantGroups) {
		t.Errorf("groups %+v", groups)
	}
}

func TestReadMapsAVCard4GroupCard(t *testing.T) {
	people, groups := vcard.Read([]vcard.Entry{
		{ID: "a", Card: card(t, "VERSION:4.0", "UID:urn:uuid:a1", "FN:Ann", "TEL;VALUE=uri;TYPE=\"cell,voice\":tel:+33-6", "BDAY:--0229", "EMAIL;TYPE=home,work:ann@x.test")},
		{ID: "g", Card: card(t, "VERSION:4.0", "UID:g1", "KIND:group", "N:Team;;;;", "MEMBER:urn:uuid:A1")},
		{ID: "n", Card: card(t, "VERSION:4.0", "KIND:group", "FN:no uid")},
		{ID: "b", Card: card(t, "VERSION:4.0", "FN:Bea", "BDAY:20260231", "BDAY:x")},
	})
	if len(people) != 2 || !reflect.DeepEqual(people[0].Groups, []string{"g1"}) || people[0].Birthday != "--02-29" ||
		people[0].Phones[0] != (contacts.Phone{Number: "+33-6", Label: contacts.LabelMobile}) || people[0].Emails[0].Label != contacts.LabelHome {
		t.Errorf("people %+v", people)
	}
	if people[1].Birthday != "" || people[1].Groups != nil {
		t.Errorf("a birthday that does not exist, or a card without group: %+v", people[1])
	}
	if !reflect.DeepEqual(groups, []contacts.Group{{ID: "g1", Name: "Team"}}) {
		t.Errorf("groups %+v", groups)
	}
	if !vcard.IsGroup(card(t, "VERSION:4.0", "KIND:Group")) || vcard.IsGroup(card(t, "VERSION:4.0", "KIND:individual")) {
		t.Error("IsGroup")
	}
}

func TestNewCardIsAVCard4Card(t *testing.T) {
	c, err := vcard.NewCard(contacts.Draft{
		GivenName: "Ann", FamilyName: "Lee; Jr", Organization: "Acme", Emails: []contacts.Email{{Address: "ann@acme.test", Label: contacts.LabelWork}, {Address: " "}},
		Phones:    []contacts.Phone{{Number: "+33 6", Label: contacts.LabelMobile}, {Number: "01", Label: contacts.LabelHome}, {Number: "02", Label: contacts.LabelOther}},
		Addresses: []contacts.Address{{Street: "1 Main St", City: "Springfield", Label: contacts.LabelOther}},
		Birthday:  "--04-12", URLs: []string{"https://ann.test", ""}, Notes: "Line 1\nLine, 2",
	}, "urn:uuid:x", now)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := govcard.NewEncoder(&b).Encode(c); err != nil {
		t.Fatal(err)
	}
	raw := b.String()
	for _, want := range []string{
		"VERSION:4.0\r\n", "UID:urn:uuid:x\r\n", "FN:Ann Lee; Jr\r\n", "N:Lee\\, Jr;Ann;;;\r\n", "ORG:Acme\r\n",
		"EMAIL;TYPE=work:ann@acme.test\r\n", "TEL;TYPE=cell:+33 6\r\n", "TEL;TYPE=home:01\r\n", "TEL:02\r\n",
		"ADR:;;1 Main St;Springfield;;;\r\n", "BDAY:--0412\r\n", "URL:https://ann.test\r\n", "NOTE:Line 1\\nLine\\, 2\r\n",
		"REV:20261127T100000Z\r\n", "PRODID:" + vcard.ProductID,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("the card lacks %q:\n%s", want, raw)
		}
	}
	back := vcard.Contact(c)
	if back.FamilyName != "Lee, Jr" || back.Birthday != "--04-12" || len(back.Emails) != 1 || len(back.URLs) != 1 {
		t.Errorf("read back %+v", back)
	}
	if _, err := vcard.NewCard(contacts.Draft{Notes: "no name"}, "u", now); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("a draft without a name: %v", err)
	}
	if _, err := vcard.NewCard(contacts.Draft{DisplayName: "X", Birthday: "1985-02-30"}, "u", now); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("a birthday that does not exist: %v", err)
	}
	c4, _ := vcard.NewCard(contacts.Draft{DisplayName: "X", Birthday: "1985-04-12"}, "u", now)
	if c4.Value(govcard.FieldBirthday) != "19850412" {
		t.Errorf("BDAY %q", c4.Value(govcard.FieldBirthday))
	}
}

func ptr[T any](v T) *T { return &v }

func TestUpdateKeepsTheVersionAndWhatThePatchDoesNotName(t *testing.T) {
	c := icloud(t)[0].Card
	err := vcard.Update(c, contacts.Patch{
		GivenName: ptr("Robert"), Organization: ptr("Globex"), JobTitle: ptr(""),
		Emails:   &[]contacts.Email{{Address: "robert@globex.test", Label: contacts.LabelWork}},
		Birthday: ptr("--05-01"), Notes: ptr("New note"),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	got := vcard.Contact(c)
	if c.Value(govcard.FieldVersion) != "3.0" || got.GivenName != "Robert" || got.FamilyName != "Martin" || got.DisplayName != "Bob Martin" ||
		got.Organization != "Globex" || got.JobTitle != "" || len(got.Emails) != 1 || got.Birthday != "--05-01" || got.Notes != "New note" ||
		len(got.Phones) != 3 || len(got.Addresses) != 1 || got.Nickname != "Bobby" {
		t.Errorf("updated %+v", got)
	}
	if c.Value(govcard.FieldOrganization) != "Globex;Sales" {
		t.Errorf("ORG %q: the unit is lost", c.Value(govcard.FieldOrganization))
	}
	if bday := c.Get(govcard.FieldBirthday); bday.Value != "1604-05-01" || bday.Params.Get("X-APPLE-OMIT-YEAR") != "1604" {
		t.Errorf("a vCard 3.0 birthday without year: %+v", bday)
	}
	if c.Value("PHOTO") != "AAAA" || c.Value(govcard.FieldCategories) != "Clients,Fair 2026" || c.Value(govcard.FieldRevision) != "20261127T100000Z" {
		t.Errorf("a property the patch does not name changed: %v", c)
	}
	if len(c["X-ABLABEL"]) != 0 {
		t.Errorf("the label of the replaced email is left: %+v", c["X-ABLABEL"])
	}
	if err := vcard.Update(c, contacts.Patch{Birthday: ptr("1990-06-15"), DisplayName: ptr("")}, now); err != nil {
		t.Fatal(err)
	}
	if c.Value(govcard.FieldBirthday) != "1990-06-15" || c.Value(govcard.FieldFormattedName) != "Robert Martin" {
		t.Errorf("BDAY %q, FN %q", c.Value(govcard.FieldBirthday), c.Value(govcard.FieldFormattedName))
	}
	before := vcard.Contact(c)
	if err := vcard.Update(c, contacts.Patch{Birthday: ptr("someday")}, now); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("an invalid birthday: %v", err)
	}
	if !reflect.DeepEqual(vcard.Contact(c), before) {
		t.Error("a refused update changed the card")
	}
	bare := card(t, "VERSION:4.0", "UID:x", "EMAIL:only@x.test")
	if err := vcard.Update(bare, contacts.Patch{Phones: &[]contacts.Phone{{Number: "1", Label: contacts.LabelWork}}, Birthday: ptr(""), Nickname: ptr("N"), Organization: ptr("")}, now); err != nil {
		t.Fatal(err)
	}
	if bare.Value(govcard.FieldFormattedName) != "only@x.test" || bare.Value(govcard.FieldTelephone) != "1" || bare.Value(govcard.FieldNickname) != "N" {
		t.Errorf("a card without FN gets one: %v", bare)
	}
	if err := vcard.Update(card(t, "UID:x"), contacts.Patch{DisplayName: ptr("Z"), Addresses: &[]contacts.Address{{City: "Lyon", Label: contacts.LabelWork}}, URLs: &[]string{"u"}}, now); err != nil {
		t.Errorf("a card without VERSION: %v", err)
	}
}

func TestParseSkipsAndCountsTheCardsThatDoNotParse(t *testing.T) {
	raw := strings.Join([]string{
		"junk before",
		"BEGIN:VCARD", "VERSION:3.0", "FN:Ann", "END:VCARD",
		"begin:vcard", "VERSION:4.0", "FN:Bob", "end:vcard",
		"BEGIN:VCARD", "VERSION:4.0", "FN:Left open",
		"BEGIN:VCARD", "VERSION:4.0", "FN:Carl", "END:VCARD",
		"BEGIN:VCARD", "END:VCARD",
		"BEGIN:VCARD", "FN:Never closed",
	}, "\n")
	blocks, skipped, err := vcard.Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range blocks {
		names = append(names, b.Card.Value(govcard.FieldFormattedName)+"@"+string(rune('0'+b.Index)))
	}
	if strings.Join(names, ",") != "Ann@0,Bob@1,Carl@3" || skipped != 3 {
		t.Errorf("parsed %v, skipped %d", names, skipped)
	}
	if blocks[0].Digest == blocks[1].Digest || len(blocks[0].Digest) != 16 {
		t.Errorf("digests %q %q", blocks[0].Digest, blocks[1].Digest)
	}
	if _, skipped, _ := vcard.Parse(strings.NewReader("not a card\n")); skipped != 1 {
		t.Errorf("text without a card: %d skipped", skipped)
	}
	if blocks, skipped, _ := vcard.Parse(strings.NewReader("\n\n")); len(blocks) != 0 || skipped != 0 {
		t.Errorf("an empty file: %v, %d", blocks, skipped)
	}
	long := "BEGIN:VCARD\nPHOTO:" + strings.Repeat("A", 5<<20) + "\nEND:VCARD\n"
	if blocks, skipped, err := vcard.Parse(strings.NewReader("BEGIN:VCARD\nFN:A\nEND:VCARD\n" + long)); err != nil || len(blocks) != 1 || skipped != 1 {
		t.Errorf("a line too long: %d, %d, %v", len(blocks), skipped, err)
	}
	if _, _, err := vcard.Parse(failing{}); err == nil {
		t.Error("a read failure is not an error")
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("disk") }

// iCloud escapes ; and : that go-vcard leaves escaped, and its encoder
// would escape again: the properties a patch leaves are kept as written.
func TestEditKeepsTheUntouchedPropertiesAsWritten(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VCARD", "VERSION:3.0", "UID:BOB-1", "FN:Bob Martin", `ORG:Foo\;Bar;Sales`,
		`item1.URL;type=pref:http\://bob.test/a\:b`, "item1.X-ABLabel:_$!<HomePage>!$_",
		"CATEGORIES:Clients,Fair 2026", `NOTE:one\; two\, three\nfour`,
		"PHOTO;ENCODING=b;TYPE=JPEG:AAAA", " BBBB", "TITLE:Old", "END:VCARD", "",
	}, "\r\n")
	out, err := vcard.Edit([]byte(raw), contacts.Patch{JobTitle: ptr("Buyer")}, now)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, line := range []string{
		`ORG:Foo\;Bar;Sales`, `item1.URL;type=pref:http\://bob.test/a\:b`, "item1.X-ABLabel:_$!<HomePage>!$_",
		"CATEGORIES:Clients,Fair 2026", `NOTE:one\; two\, three\nfour`, "PHOTO;ENCODING=b;TYPE=JPEG:AAAA\r\n BBBB",
		"TITLE:Buyer", "REV:20261127T100000Z", "BEGIN:VCARD\r\nVERSION:3.0\r\n",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("no %q in\n%s", line, got)
		}
	}
	if strings.Contains(got, `\\`) || strings.Contains(got, "TITLE:Old") || !strings.HasSuffix(got, "END:VCARD\r\n") {
		t.Errorf("rewritten\n%s", got)
	}
	// Twice: still the same untouched lines.
	again, err := vcard.Edit(out, contacts.Patch{Nickname: ptr("Bobby")}, now)
	if err != nil || !strings.Contains(string(again), `ORG:Foo\;Bar;Sales`) || !strings.Contains(string(again), "NICKNAME:Bobby") {
		t.Errorf("again %s %v", again, err)
	}
	c := vcard.Contact(card(t, "VERSION:3.0", "FN:X", `URL:http\://bob.test`, `ORG:Foo\;Bar;Sales`))
	if len(c.URLs) != 1 || c.URLs[0] != "http://bob.test" || c.Organization != "Foo;Bar" {
		t.Errorf("read %+v", c)
	}
	// A card without VERSION gets one after its BEGIN.
	out, err = vcard.Edit([]byte("BEGIN:VCARD\nFN:Y\nEND:VCARD\n"), contacts.Patch{JobTitle: ptr("T")}, now)
	if err != nil || !strings.HasPrefix(string(out), "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Y\r\n") {
		t.Errorf("no version %q %v", out, err)
	}
	// A replaced URL takes its Apple label with it.
	out, _ = vcard.Edit([]byte(raw), contacts.Patch{URLs: &[]string{"https://new.test"}}, now)
	if strings.Contains(string(out), "X-ABLabel") || !strings.Contains(string(out), "URL:https://new.test") {
		t.Errorf("urls %s", out)
	}
	if _, err := vcard.Edit([]byte("nothing"), contacts.Patch{}, now); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("no card: %v", err)
	}
	if _, err := vcard.Edit([]byte(raw), contacts.Patch{Birthday: ptr("never")}, now); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("invalid: %v", err)
	}
}
