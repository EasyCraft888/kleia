package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/oauth"
)

// static hands out one access token.
type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var allowed = static{tok: oauth.Token{Access: "tok", Scopes: Scopes}}

var account = contacts.Account{ID: "perso", Kind: contacts.KindGoogle, Address: "alice@gmail.test", OAuth: &contacts.OAuthAccount{
	MailAccount: "perso", RefreshToken: "module/contacts/accounts/perso/refreshtoken",
}}

// seen is a request the fake API received.
type seen struct {
	method, path string
	query        url.Values
	body         string
}

// fakeAPI is the People API and the user info on loopback, answering the
// recorded responses of testdata/.
type fakeAPI struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seen
	// status forces the answer of every request: a status and a recorded
	// error.
	status int
	file   string
	// write forces the answer of a write only.
	writeStatus int
	writeFile   string
}

func newAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeAPI) opts() []Option {
	return []Option{WithBaseURL(f.URL + "/v1"), WithUserInfoURL(f.URL + "/userinfo"), WithHTTPClient(f.Client())}
}

func recorded(name string) []byte {
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		panic(err)
	}
	return data
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, seen{r.Method, r.URL.EscapedPath(), r.URL.Query(), string(body)})
	status, file, writeStatus, writeFile := f.status, f.file, f.writeStatus, f.writeFile
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	answer := func(status int, name string) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(status)
		if name != "" {
			_, _ = w.Write(recorded(name))
		}
	}
	if status != 0 {
		answer(status, file)
		return
	}
	if writeStatus != 0 && r.Method != http.MethodGet {
		answer(writeStatus, writeFile)
		return
	}
	path := r.URL.EscapedPath()
	switch {
	case r.Method == http.MethodGet && path == "/userinfo":
		answer(http.StatusOK, "userinfo.json")
	case r.Method == http.MethodGet && path == "/v1/contactGroups":
		answer(http.StatusOK, "contactGroups.json")
	case r.Method == http.MethodGet && path == "/v1/people/me/connections":
		if r.URL.Query().Get("pageToken") == "page-2" {
			answer(http.StatusOK, "connections_2.json")
			return
		}
		answer(http.StatusOK, "connections.json")
	case r.Method == http.MethodGet && path == "/v1/people/c9876543210987654321":
		answer(http.StatusOK, "person.json")
	case r.Method == http.MethodGet && path == "/v1/people/c2222333344445555666":
		answer(http.StatusOK, "person_rich.json")
	case r.Method == http.MethodPatch && path == "/v1/people/c2222333344445555666:updateContact":
		answer(http.StatusOK, "person_rich.json")
	case r.Method == http.MethodPost && path == "/v1/people:createContact":
		answer(http.StatusOK, "person_created.json")
	case r.Method == http.MethodPatch && path == "/v1/people/c9876543210987654321:updateContact":
		answer(http.StatusOK, "person.json")
	default:
		answer(http.StatusNotFound, "error_404.json")
	}
}

func (f *fakeAPI) seen() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.requests...)
}

func open(t *testing.T, f *fakeAPI) *Adapter {
	t.Helper()
	a, err := New(account, allowed, f.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func id(t *testing.T, resource string) contacts.ContactID {
	t.Helper()
	got, err := contacts.EncodeID(idVersion, resource)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestGroupsAreTheUsersOwn(t *testing.T) {
	f := newAPI(t)
	groups, err := open(t, f).Groups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []contacts.Group{{ID: "4f1e0b2a8c3d7e61", Name: "Chantier Lilas"}, {ID: "7a2b9c4d", Name: "Famille"}}
	if len(groups) != 2 || groups[0] != want[0] || groups[1] != want[1] {
		t.Errorf("groups %+v", groups)
	}
}

func TestListReadsEveryPageThenSelects(t *testing.T) {
	f := newAPI(t)
	page, err := open(t, f).List(context.Background(), contacts.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contacts) != 3 || page.Truncated {
		t.Fatalf("page %+v", page)
	}
	var names []string
	for _, c := range page.Contacts {
		names = append(names, contacts.Name(c))
	}
	if strings.Join(names, ", ") != "Bob Martin, Hélène Dupré, Plomberie Générale" {
		t.Errorf("sorted by name: %v", names)
	}
	h := page.Contacts[1]
	if h.ID != id(t, "people/c4561238790123456789") || h.Version != "%EgcBAgMJLjc9GgQBAgUHIgxtR0F2ZUR6ZW9hcz0=" ||
		h.GivenName != "Hélène" || h.FamilyName != "Dupré" || h.Nickname != "Léna" || h.Organization != "Atelier Dupré" ||
		h.JobTitle != "Architecte" || h.Birthday != "--03-14" || h.Notes != "Met at the <b>2025</b> fair." ||
		len(h.URLs) != 1 || h.URLs[0] != "https://atelier.test" {
		t.Errorf("Hélène %+v", h)
	}
	if len(h.Emails) != 2 || h.Emails[0] != (contacts.Email{Address: "Helene.Dupre@atelier.test", Label: contacts.LabelWork}) ||
		h.Emails[1].Label != contacts.LabelHome {
		t.Errorf("emails %+v", h.Emails)
	}
	if len(h.Phones) != 2 || h.Phones[0].Label != contacts.LabelMobile || h.Phones[1].Label != contacts.LabelOther {
		t.Errorf("phones %+v", h.Phones)
	}
	if len(h.Addresses) != 1 || h.Addresses[0] != (contacts.Address{
		Street: "12 rue des Lilas", City: "Paris", PostalCode: "75011", Country: "France", Label: contacts.LabelWork,
	}) {
		t.Errorf("addresses %+v", h.Addresses)
	}
	if len(h.Groups) != 1 || h.Groups[0] != "4f1e0b2a8c3d7e61" {
		t.Errorf("groups %v", h.Groups)
	}
	bob, plumber := page.Contacts[0], page.Contacts[2]
	if bob.DisplayName != "Bob Martin" || bob.Birthday != "1985-11-02" || len(bob.Groups) != 0 {
		t.Errorf("Bob: the primary name, no system group: %+v", bob)
	}
	if plumber.Notes != "Urgent only\nAsk for Marc" {
		t.Errorf("HTML notes as text: %q", plumber.Notes)
	}
	r := f.seen()[0]
	if r.query.Get("personFields") != personFields || r.query.Get("pageSize") != "1000" {
		t.Errorf("request %+v", r)
	}
}

func TestListFiltersByGroupAndText(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	for text, want := range map[string]int{"helene": 1, "DUPRE atelier": 1, "+33 6 12": 1, "0612": 1, "plomberie": 1, "nobody": 0, "": 3} {
		page, err := a.List(context.Background(), contacts.Query{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Contacts) != want {
			t.Errorf("%q: %d contacts, want %d", text, len(page.Contacts), want)
		}
	}
	page, err := a.List(context.Background(), contacts.Query{Group: "4f1e0b2a8c3d7e61", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contacts) != 1 || !page.Truncated || page.Contacts[0].DisplayName != "Hélène Dupré" {
		t.Errorf("group, limit: %+v", page)
	}
}

func TestGet(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	c, err := a.Get(context.Background(), id(t, "people/c9876543210987654321"))
	if err != nil {
		t.Fatal(err)
	}
	if c.DisplayName != "Bob Martin" || c.Organization != "Martin & Fils" || c.JobTitle != "Gérant" || len(c.Groups) != 1 || c.Groups[0] != "7a2b9c4d" {
		t.Errorf("contact %+v", c)
	}
	for _, bad := range []contacts.ContactID{"", "not base64!", id(t, "contactGroups/x"), id(t, "people/"), id(t, "people/c1/x"), id(t, "people/me"), id(t, "people/c"), id(t, "people/c1x"), id(t, "people/c1?x")} {
		if _, err := a.Get(context.Background(), bad); !errors.Is(err, contacts.ErrContactNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := a.Get(context.Background(), id(t, "people/c404")); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("gone: %v", err)
	}
}

func TestCreateWritesEveryField(t *testing.T) {
	f := newAPI(t)
	got, err := open(t, f).Create(context.Background(), contacts.Draft{
		GivenName: "Zoé", FamilyName: "Leroy", Organization: "Leroy SA",
		Emails:    []contacts.Email{{Address: " zoe@leroy.test ", Label: contacts.LabelMobile}},
		Phones:    []contacts.Phone{{Number: "07 00 00 00 00", Label: contacts.LabelMobile}},
		Addresses: []contacts.Address{{City: "Lyon", Label: contacts.LabelHome}},
		Birthday:  "1990-05-12", URLs: []string{"https://leroy.test"}, Notes: "VIP",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != id(t, "people/c5555666677778888999") {
		t.Errorf("id %q", got)
	}
	var body person
	r := f.seen()[0]
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Names[0].GivenName != "Zoé" || body.Organizations[0].Name != "Leroy SA" ||
		body.EmailAddresses[0] != (typedValue{Value: "zoe@leroy.test", Type: "other"}) ||
		body.PhoneNumbers[0].Type != "mobile" || body.Addresses[0].Type != "home" ||
		*body.Birthdays[0].Date != (date{Year: 1990, Month: 5, Day: 12}) || body.Biographies[0].ContentType != "TEXT_PLAIN" ||
		body.URLs[0].Value != "https://leroy.test" || body.ETag != "" || body.ResourceName != "" {
		t.Errorf("body %s", r.body)
	}
	if _, err := open(t, f).Create(context.Background(), contacts.Draft{GivenName: "X", Birthday: "12/05/1990"}); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("a bad birthday: %v", err)
	}
}

func TestUpdateSendsTheEtagReadAndTheFieldsChanged(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	bob := id(t, "people/c9876543210987654321")
	given, emails := "Robert", []contacts.Email{}
	err := a.Update(context.Background(), bob, contacts.Patch{GivenName: &given, Emails: &emails}, "%EgcBAgMJLjc9GgQBAgUHIgxGa1p0dWdrb1BjMD0=")
	if err != nil {
		t.Fatal(err)
	}
	reqs := f.seen()
	if len(reqs) != 2 || reqs[0].method != http.MethodGet || reqs[1].method != http.MethodPatch {
		t.Fatalf("requests %+v", reqs)
	}
	w := reqs[1]
	if w.query.Get("updatePersonFields") != "names,emailAddresses" {
		t.Errorf("mask %v", w.query)
	}
	var body person
	if err := json.Unmarshal([]byte(w.body), &body); err != nil {
		t.Fatal(err)
	}
	if body.ETag != "%EgcBAgMJLjc9GgQBAgUHIgxGa1p0dWdrb1BjMD0=" || len(body.Names) != 1 || body.Names[0].GivenName != "Robert" ||
		body.Names[0].FamilyName != "Martin" || len(body.EmailAddresses) != 0 || len(body.Organizations) != 0 {
		t.Errorf("body %s", w.body)
	}
}

func TestUpdateNeverOverwritesAChangedContact(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	bob := id(t, "people/c9876543210987654321")
	notes := "x"
	if err := a.Update(context.Background(), bob, contacts.Patch{Notes: &notes}, "%stale"); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("stale version: %v", err)
	}
	if n := len(f.seen()); n != 1 {
		t.Errorf("written anyway: %d requests", n)
	}
	f.writeStatus, f.writeFile = http.StatusBadRequest, "error_400_etag.json"
	if err := a.Update(context.Background(), bob, contacts.Patch{Notes: &notes}, "%EgcBAgMJLjc9GgQBAgUHIgxGa1p0dWdrb1BjMD0="); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("Google's stale etag: %v", err)
	}
	f.writeStatus, f.writeFile = http.StatusBadRequest, "error_400.json"
	if err := a.Update(context.Background(), bob, contacts.Patch{Notes: &notes}, "%EgcBAgMJLjc9GgQBAgUHIgxGa1p0dWdrb1BjMD0="); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("refused body: %v", err)
	}
	if err := a.Update(context.Background(), bob, contacts.Patch{}, "v"); err != nil {
		t.Errorf("an empty patch: %v", err)
	}
	if err := a.Update(context.Background(), "x", contacts.Patch{Notes: &notes}, "v"); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("a bad id: %v", err)
	}
}

func TestFailuresAreClassified(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusUnauthorized, "", contacts.ErrAuthFailed},
		{http.StatusForbidden, "error_403_scope.json", contacts.ErrScopeMissing},
		{http.StatusForbidden, "error_403_forbidden.json", contacts.ErrReadOnly},
		{http.StatusTooManyRequests, "", contacts.ErrUnreachable},
		{http.StatusInternalServerError, "", contacts.ErrUnreachable},
	} {
		f := newAPI(t)
		f.status, f.file = c.status, c.file
		if _, err := open(t, f).List(context.Background(), contacts.Query{}); !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v", c.status, c.file, err)
		}
	}
	f := newAPI(t)
	f.Close()
	if _, err := open(t, f).Groups(context.Background()); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("closed: %v", err)
	}
	failing, _ := New(account, static{err: oauth.ErrAuthFailed}, newAPI(t).opts()...)
	if _, err := failing.Groups(context.Background()); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Errorf("a refused refresh token: %v", err)
	}
	if _, err := New(contacts.Account{ID: "x"}, allowed); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("not OAuth: %v", err)
	}
	if _, err := New(account, nil); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no tokens: %v", err)
	}
}

// richEtag is the etag of testdata/person_rich.json.
const richEtag = "%EgcBAgMJLjc9GgQBAgUHIgxSaWNoUGVyc29uMD0="

// update writes p to the person of testdata/person_rich.json and gives the
// body sent, decoded.
func update(t *testing.T, p contacts.Patch) (map[string]json.RawMessage, rawPerson) {
	t.Helper()
	f := newAPI(t)
	if err := open(t, f).Update(context.Background(), id(t, "people/c2222333344445555666"), p, richEtag); err != nil {
		t.Fatal(err)
	}
	reqs := f.seen()
	w := reqs[len(reqs)-1]
	var fields map[string]json.RawMessage
	var body rawPerson
	if err := json.Unmarshal([]byte(w.body), &fields); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(w.body), &body); err != nil {
		t.Fatal(err)
	}
	if string(fields["etag"]) != `"`+richEtag+`"` {
		t.Errorf("etag %s", fields["etag"])
	}
	return fields, body
}

func TestUpdateOfAGivenNameDropsTheDisplayNameRead(t *testing.T) {
	given := "Annette"
	_, body := update(t, contacts.Patch{GivenName: &given})
	if len(body.Names) != 1 {
		t.Fatalf("names %v", body.Names)
	}
	n := body.Names[0]
	for k, want := range map[string]string{
		"givenName": "Annette", "familyName": "Petit", "middleName": "Marie", "honorificPrefix": "Dr", "phoneticGivenName": "an",
		"unstructuredName": "", "displayName": "", "displayNameLastFirst": "",
	} {
		if got := stringOf(n, k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}

func TestUpdateOfADisplayNameAloneLetsGoogleParseIt(t *testing.T) {
	display := "Anne Durand"
	_, body := update(t, contacts.Patch{DisplayName: &display})
	if len(body.Names) != 1 {
		t.Fatalf("names %v", body.Names)
	}
	n := body.Names[0]
	for k, want := range map[string]string{
		"unstructuredName": "Anne Durand", "givenName": "", "familyName": "", "middleName": "", "honorificPrefix": "",
		"displayName": "", "phoneticGivenName": "an",
	} {
		if got := stringOf(n, k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	both := "Annette"
	_, body = update(t, contacts.Patch{DisplayName: &display, GivenName: &both})
	if n := body.Names[0]; stringOf(n, "unstructuredName") != "Anne Durand" || stringOf(n, "givenName") != "Annette" ||
		stringOf(n, "familyName") != "Petit" || stringOf(n, "middleName") != "Marie" {
		t.Errorf("both: %v", n)
	}
	empty := ""
	if _, body := update(t, contacts.Patch{DisplayName: &empty}); len(body.Names) != 1 || stringOf(body.Names[0], "unstructuredName") != "" ||
		stringOf(body.Names[0], "givenName") != "" || stringOf(body.Names[0], "phoneticGivenName") != "an" {
		t.Errorf("a name cleared, its phonetic name kept: %v", body.Names)
	}
}

func TestUpdateKeepsTheScalarSubFieldsNotModelled(t *testing.T) {
	nick, org, title := "Anouk", "Clinique Saint-Luc", ""
	_, body := update(t, contacts.Patch{Nickname: &nick, Organization: &org, JobTitle: &title})
	if len(body.Nicknames) != 2 || stringOf(body.Nicknames[0], "value") != "Nanou" || stringOf(body.Nicknames[1], "value") != "Anouk" {
		t.Errorf("nicknames: the primary one changed, %v", body.Nicknames)
	}
	if len(body.Organizations) != 2 {
		t.Fatalf("organizations %v", body.Organizations)
	}
	o := body.Organizations[0]
	if stringOf(o, "name") != "Clinique Saint-Luc" || stringOf(o, "title") != "" || stringOf(o, "department") != "Cardiologie" {
		t.Errorf("primary organization %v", o)
	}
	if stringOf(body.Organizations[1], "name") != "Université de Lyon" || stringOf(body.Organizations[1], "title") != "Chargée de cours" {
		t.Errorf("other organization %v", body.Organizations[1])
	}
	empty := ""
	_, body = update(t, contacts.Patch{Nickname: &empty})
	if len(body.Nicknames) != 1 || stringOf(body.Nicknames[0], "value") != "Nanou" {
		t.Errorf("the primary nickname cleared: %v", body.Nicknames)
	}
}

func TestUpdateKeepsTheSubFieldsOfTheEntriesUnchanged(t *testing.T) {
	emails := []contacts.Email{
		{Address: "ANNE.PETIT@parc.test", Label: contacts.LabelWork},
		{Address: "anne@perso.test", Label: contacts.LabelOther},
		{Address: "new@x.test", Label: contacts.LabelHome},
	}
	phones := []contacts.Phone{{Number: "+33 4 72 00 00 00", Label: contacts.LabelHome}, {Number: "06 00 00 00 00", Label: contacts.LabelMobile}}
	addresses := []contacts.Address{
		{Street: "1 place Bellecour", City: "Lyon", PostalCode: "69002", Country: "France", Label: contacts.LabelWork},
		{City: "Chambéry", Label: contacts.LabelHome},
	}
	fields, body := update(t, contacts.Patch{Emails: &emails, Phones: &phones, Addresses: &addresses})
	if fields["names"] != nil || fields["organizations"] != nil {
		t.Errorf("fields not changed sent: %v", fields)
	}
	if len(body.EmailAddresses) != 3 {
		t.Fatalf("emails %v", body.EmailAddresses)
	}
	e := body.EmailAddresses
	if stringOf(e[0], "value") != "ANNE.PETIT@parc.test" || stringOf(e[0], "displayName") != "Dr Petit" || stringOf(e[0], "type") != "work" {
		t.Errorf("same address, its display name kept: %v", e[0])
	}
	if stringOf(e[1], "type") != "school" || stringOf(e[1], "formattedType") != "School" {
		t.Errorf("a custom type of the same label kept: %v", e[1])
	}
	if stringOf(e[2], "value") != "new@x.test" || stringOf(e[2], "type") != "home" || len(e[2]) != 2 {
		t.Errorf("a new address: %v", e[2])
	}
	p := body.PhoneNumbers
	if len(p) != 2 || stringOf(p[0], "type") != "home" || stringOf(p[0], "canonicalForm") != "+33472000000" ||
		stringOf(p[1], "value") != "06 00 00 00 00" || stringOf(p[1], "type") != "mobile" {
		t.Errorf("phones %v", p)
	}
	a := body.Addresses
	if len(a) != 2 || stringOf(a[0], "extendedAddress") != "Bâtiment B" || stringOf(a[0], "poBox") != "BP 12" ||
		stringOf(a[0], "countryCode") != "FR" {
		t.Errorf("the address unchanged keeps its sub-fields: %v", a)
	}
	if stringOf(a[1], "city") != "Chambéry" || stringOf(a[1], "countryCode") != "" || stringOf(a[1], "type") != "home" {
		t.Errorf("a changed address is new: %v", a[1])
	}
}
