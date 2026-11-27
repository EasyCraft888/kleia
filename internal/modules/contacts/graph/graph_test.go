package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/oauth"
)

type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var allowed = static{tok: oauth.Token{Access: "tok", Scopes: Scopes}}

var account = contacts.Account{ID: "work", Kind: contacts.KindMicrosoft, Address: "alice@contoso.test", OAuth: &contacts.OAuthAccount{
	MailAccount: "work", ClientID: "app", Tenant: "contoso.test", RefreshToken: "module/contacts/accounts/work/refreshtoken",
}}

const (
	suppliers = "AAMkAGVmMDEzMTM4LTZmYWUtNDdkNC1hMDZiLTU1OGY5OTZhYmY4OAAuAAAAAAAiQ8W967B7TKBjgx9rVEURAQAiIsqMbYjsT5e-T7KzowPTAAAAAAEOAAA="
	supplier  = "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AIiLKjG2I7E-Xvk-ys6MD0wAAAWwhyAAA"
	changeKey = "EQAAABYAAAAiIsqMbYjsT5e+T7KzowPTAAABbCJz"
)

type seen struct {
	method, path, query, ifMatch, prefer, body string
}

// fakeAPI is Graph on loopback, answering the recorded responses of
// testdata/.
type fakeAPI struct {
	*httptest.Server
	mu          sync.Mutex
	requests    []seen
	status      int
	file        string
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
	return []Option{WithBaseURL(f.URL + "/v1.0/me"), WithHTTPClient(f.Client())}
}

func (f *fakeAPI) recorded(name string) []byte {
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		panic(err)
	}
	return bytes.ReplaceAll(data, []byte("NEXT/"), []byte(f.URL+"/"))
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, seen{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("If-Match"), r.Header.Get("Prefer"), string(body)})
	status, file, writeStatus, writeFile := f.status, f.file, f.writeStatus, f.writeFile
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	answer := func(status int, name string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if name != "" {
			_, _ = w.Write(f.recorded(name))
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
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/v1.0/me")
	switch {
	case r.Method == http.MethodGet && path == "":
		answer(http.StatusOK, "me.json")
	case r.Method == http.MethodGet && path == "/contactFolders":
		answer(http.StatusOK, "contactFolders.json")
	case r.Method == http.MethodGet && path == "/contacts":
		if r.URL.Query().Get("$skip") == "1" {
			answer(http.StatusOK, "contacts_default_2.json")
			return
		}
		answer(http.StatusOK, "contacts_default.json")
	case r.Method == http.MethodGet && path == "/contactFolders/"+suppliers+"/contacts":
		answer(http.StatusOK, "contacts_suppliers.json")
	case r.Method == http.MethodGet && path == "/contacts/"+supplier:
		answer(http.StatusOK, "contact.json")
	case r.Method == http.MethodGet && path == "/contacts/AAkmalformed":
		answer(http.StatusBadRequest, "error_400_id.json")
	case r.Method == http.MethodPost && path == "/contacts":
		answer(http.StatusCreated, "contact_created.json")
	case r.Method == http.MethodPatch && path == "/contacts/"+supplier:
		answer(http.StatusOK, "contact.json")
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

func id(t *testing.T, raw string) contacts.ContactID {
	t.Helper()
	got, err := contacts.EncodeID(idVersion, raw)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestGroupsAreTheContactFolders(t *testing.T) {
	f := newAPI(t)
	groups, err := open(t, f).Groups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0] != (contacts.Group{ID: suppliers, Name: "Suppliers"}) {
		t.Errorf("groups %+v", groups)
	}
	if r := f.seen()[0]; r.prefer != preferImmutableID {
		t.Errorf("Prefer %q", r.prefer)
	}
}

func TestListReadsTheDefaultFolderAndEveryFolder(t *testing.T) {
	f := newAPI(t)
	page, err := open(t, f).List(context.Background(), contacts.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contacts) != 3 || page.Truncated {
		t.Fatalf("page %+v", page)
	}
	ana, fabrikam, juergen := page.Contacts[0], page.Contacts[1], page.Contacts[2]
	if juergen.DisplayName != "Jürgen Weiß" || juergen.FamilyName != "Weiß" || juergen.Organization != "Contoso GmbH" ||
		juergen.JobTitle != "Head of Sales" || juergen.Birthday != "1978-02-28" || juergen.Version != "EQAAABYAAAAiIsqMbYjsT5e+T7KzowPTAAABbCJh" ||
		juergen.Notes != "Prefers calls\nNot before 9" || len(juergen.URLs) != 1 || len(juergen.Groups) != 0 {
		t.Errorf("Jürgen %+v", juergen)
	}
	if len(juergen.Emails) != 2 || juergen.Emails[0] != (contacts.Email{Address: "Juergen.Weiss@contoso.test", Label: contacts.LabelOther}) {
		t.Errorf("emails %+v", juergen.Emails)
	}
	if len(juergen.Phones) != 2 || juergen.Phones[0] != (contacts.Phone{Number: "+49 151 2345678", Label: contacts.LabelMobile}) ||
		juergen.Phones[1].Label != contacts.LabelWork {
		t.Errorf("phones %+v", juergen.Phones)
	}
	if len(juergen.Addresses) != 1 || juergen.Addresses[0] != (contacts.Address{
		Street: "Friedrichstraße 1", City: "Berlin", PostalCode: "10117", Country: "Germany", Label: contacts.LabelWork,
	}) {
		t.Errorf("addresses %+v", juergen.Addresses)
	}
	if ana.Birthday != "--07-09" || ana.Notes != "Plain text, a <3 heart" || ana.Addresses[0].Label != contacts.LabelHome ||
		ana.Phones[0].Label != contacts.LabelHome {
		t.Errorf("Ana %+v", ana)
	}
	if len(fabrikam.Groups) != 1 || fabrikam.Groups[0] != suppliers || fabrikam.Addresses[0].Label != contacts.LabelOther {
		t.Errorf("Fabrikam %+v", fabrikam)
	}
}

func TestListOfAFolderAndText(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	page, err := a.List(context.Background(), contacts.Query{Group: suppliers})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contacts) != 1 || page.Contacts[0].DisplayName != "Fabrikam Supplies" {
		t.Errorf("folder %+v", page)
	}
	for text, want := range map[string]int{"juergen": 1, "weiss": 1, "müller": 0, "weiß": 1, "0151 2345678": 1, "fabrikam": 2, "+1 425": 1} {
		page, err := a.List(context.Background(), contacts.Query{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Contacts) != want {
			t.Errorf("%q: %d contacts, want %d", text, len(page.Contacts), want)
		}
	}
}

func TestGetAndItsFolder(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	c, err := a.Get(context.Background(), id(t, supplier))
	if err != nil {
		t.Fatal(err)
	}
	if c.DisplayName != "Fabrikam Supplies" || len(c.Groups) != 1 || c.Groups[0] != suppliers || c.Version != changeKey {
		t.Errorf("contact %+v", c)
	}
	if _, err := a.Get(context.Background(), id(t, "AAkgone")); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := a.Get(context.Background(), "bad!"); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := a.Get(context.Background(), id(t, "AAkmalformed")); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("an id Graph cannot read: %v", err)
	}
	n := len(f.seen())
	for _, bad := range []string{"", ".", "..", "AAk/x", "../me"} {
		if _, err := a.Get(context.Background(), id(t, bad)); !errors.Is(err, contacts.ErrContactNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(f.seen()) != n {
		t.Error("an invalid id was requested")
	}
}

func TestRenamedFollowsTheNamesItWas(t *testing.T) {
	given, family, display := "Robert", "Durand", "Bob"
	bob := contacts.Contact{DisplayName: "Bob Martin", GivenName: "Bob", FamilyName: "Martin"}
	for name, c := range map[string]struct {
		c    contacts.Contact
		p    contacts.Patch
		want string
	}{
		"given":            {bob, contacts.Patch{GivenName: &given}, "Robert Martin"},
		"both":             {bob, contacts.Patch{GivenName: &given, FamilyName: &family}, "Robert Durand"},
		"display set":      {bob, contacts.Patch{GivenName: &given, DisplayName: &display}, "Bob"},
		"a custom display": {contacts.Contact{DisplayName: "Bobby", GivenName: "Bob"}, contacts.Patch{GivenName: &given}, "Bobby"},
		"no display":       {contacts.Contact{GivenName: "Bob"}, contacts.Patch{FamilyName: &family}, "Bob Durand"},
		"no name changed":  {bob, contacts.Patch{Notes: &display}, "Bob Martin"},
	} {
		if got := renamed(c.c, c.p).DisplayName; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestCreate(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	got, err := a.Create(context.Background(), contacts.Draft{
		DisplayName: "Zoé Leroy", GivenName: "Zoé", FamilyName: "Leroy",
		Emails:    []contacts.Email{{Address: "zoe@leroy.test", Label: contacts.LabelWork}},
		Phones:    []contacts.Phone{{Number: "1", Label: contacts.LabelMobile}, {Number: "2", Label: contacts.LabelWork}, {Number: "3", Label: contacts.LabelOther}},
		Addresses: []contacts.Address{{City: "Lyon", Label: contacts.LabelHome}, {City: "Paris", Label: contacts.LabelMobile}},
		Birthday:  "1990-05-12", URLs: []string{"https://leroy.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != id(t, "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AIiLKjG2I7E-Xvk-ys6MD0wAAAWwhzQAA") {
		t.Errorf("id %q", got)
	}
	var body contact
	if err := json.Unmarshal([]byte(f.seen()[0].body), &body); err != nil {
		t.Fatal(err)
	}
	if body.GivenName != "Zoé" || body.MobilePhone != "1" || len(body.BusinessPhones) != 1 || body.HomePhones[0] != "3" ||
		body.HomeAddress.City != "Lyon" || body.OtherAddress.City != "Paris" || body.Birthday != "1990-05-12T11:59:00Z" ||
		body.BusinessHomePage != "https://leroy.test" || len(body.EmailAddresses) != 1 {
		t.Errorf("body %s", f.seen()[0].body)
	}
	for name, d := range map[string]contacts.Draft{
		"four emails":    {Emails: []contacts.Email{{Address: "a"}, {Address: "b"}, {Address: "c"}, {Address: "d"}}},
		"two mobiles":    {Phones: []contacts.Phone{{Number: "1", Label: contacts.LabelMobile}, {Number: "2", Label: contacts.LabelMobile}}},
		"two homes":      {Addresses: []contacts.Address{{Label: contacts.LabelHome}, {Label: contacts.LabelHome}}},
		"no year":        {Birthday: "--05-12"},
		"a bad birthday": {Birthday: "1990-02-30"},
		"two pages":      {URLs: []string{"a", "b"}},
	} {
		if _, err := a.Create(context.Background(), d); !errors.Is(err, contacts.ErrInvalidContact) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUpdateChecksTheChangeKeyThenWritesWithIfMatch(t *testing.T) {
	f := newAPI(t)
	a := open(t, f)
	title, birthday := "Owner", ""
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title, Birthday: &birthday}, changeKey); err != nil {
		t.Fatal(err)
	}
	reqs := f.seen()
	if len(reqs) != 2 || reqs[1].method != http.MethodPatch || reqs[1].ifMatch != `W/"EQAAABYAAAAiIsqMbYjsT5e+T7KzowPTAAABbCJz"` {
		t.Fatalf("requests %+v", reqs)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(reqs[1].body), &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 3 || body["jobTitle"] != "Owner" || body["companyName"] != "Fabrikam" || body["birthday"] != nil {
		t.Errorf("body %s", reqs[1].body)
	}
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title}, "stale"); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("stale: %v", err)
	}
	f.writeStatus, f.writeFile = http.StatusPreconditionFailed, "error_412.json"
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title}, changeKey); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("412: %v", err)
	}
	f.writeStatus, f.writeFile = http.StatusForbidden, "error_403.json"
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title}, changeKey); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("a shared folder: %v", err)
	}
	f.writeStatus, f.writeFile = http.StatusBadRequest, "error_400.json"
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title}, changeKey); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("400: %v", err)
	}
	f.writeStatus, f.writeFile = http.StatusBadRequest, "error_400_id.json"
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{JobTitle: &title}, changeKey); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("a write's malformed id is a refused body: %v", err)
	}
	if err := a.Update(context.Background(), id(t, supplier), contacts.Patch{}, changeKey); err != nil {
		t.Errorf("empty: %v", err)
	}
	if err := a.Update(context.Background(), "x", contacts.Patch{JobTitle: &title}, changeKey); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("bad id: %v", err)
	}
}

func TestFailures(t *testing.T) {
	f := newAPI(t)
	f.status, f.file = http.StatusForbidden, "error_403.json"
	if _, err := open(t, f).List(context.Background(), contacts.Query{}); !errors.Is(err, contacts.ErrScopeMissing) {
		t.Errorf("a read refused: %v", err)
	}
	if _, err := New(contacts.Account{}, allowed); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("not OAuth: %v", err)
	}
	if _, err := New(account, nil); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no tokens: %v", err)
	}
}
