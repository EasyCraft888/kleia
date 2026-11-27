package carddav_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/carddav"
	"github.com/easycraft/kleia/internal/modules/contacts/carddav/carddavtest"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type secrets map[ports.SecretRef]string

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", ports.ErrSecretNotFound
	}
	return v, nil
}

func password(p string) secrets {
	return secrets{module.AccountSecretRef(contacts.ID, "dav", carddav.SecretPassword): p}
}

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

const bob = "BEGIN:VCARD\nVERSION:3.0\nUID:bob-1\nFN:Bob Martin\nN:Martin;Bob;;;\nEMAIL;TYPE=WORK:bob@acme.test\n" +
	"TEL;TYPE=CELL:+33 6 12 34 56 78\nCATEGORIES:Clients\nPHOTO;ENCODING=b;TYPE=JPEG:AAAA\nEND:VCARD\n"

const ann = "BEGIN:VCARD\nVERSION:4.0\nUID:urn:uuid:ann-2\nFN:Ann Lee\nEMAIL:ann@lee.test\nEND:VCARD\n"

const family = "BEGIN:VCARD\nVERSION:4.0\nUID:fam-3\nKIND:group\nFN:Family\nMEMBER:urn:uuid:ann-2\nEND:VCARD\n"

type world struct {
	srv  *carddavtest.Server
	book string
	a    *carddav.Adapter
}

func account(t *testing.T, url, book string) contacts.Account {
	t.Helper()
	cfg, err := json.Marshal(map[string]string{"url": url, "username": "alice", "addressBook": book})
	if err != nil {
		t.Fatal(err)
	}
	return contacts.Account{ID: "dav", Kind: contacts.KindCardDAV, Config: cfg}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	srv := carddavtest.New("alice", "s3cret")
	t.Cleanup(srv.Close)
	w := &world{srv: srv}
	w.book = srv.AddBook("card", "Contacts", false)
	srv.AddBook("shared", "Shared", true)
	srv.Put(w.book+"bob.vcf", bob)
	srv.Put(w.book+"ann.vcf", ann)
	srv.Put(w.book+"family.vcf", family)
	w.a = w.adapter(t, srv.URL, "s3cret")
	return w
}

func (w *world) adapter(t *testing.T, url, pass string) *carddav.Adapter {
	t.Helper()
	a, err := carddav.New(account(t, url, w.book), password(pass), w.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (w *world) opts() []carddav.Option {
	return []carddav.Option{
		carddav.WithHTTPClient(w.srv.Client()), carddav.WithLookup(nil), carddav.WithNow(func() time.Time { return now }),
	}
}

func names(page contacts.Page) string {
	var out []string
	for _, c := range page.Contacts {
		out = append(out, contacts.Name(c))
	}
	return strings.Join(out, ", ")
}

func TestListAndGroups(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	page, err := w.a.List(ctx, contacts.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if names(page) != "Ann Lee, Bob Martin" || page.Truncated {
		t.Fatalf("listed %q %v", names(page), page.Truncated)
	}
	if page.Contacts[0].Version == "" || len(page.Contacts[0].Groups) != 1 || page.Contacts[0].Groups[0] != "fam-3" {
		t.Errorf("ann %+v", page.Contacts[0])
	}
	if page, _ := w.a.List(ctx, contacts.Query{Text: "0612"}); names(page) != "Bob Martin" {
		t.Errorf("by phone %q", names(page))
	}
	if page, _ := w.a.List(ctx, contacts.Query{Group: "Clients"}); names(page) != "Bob Martin" {
		t.Errorf("by category %q", names(page))
	}
	groups, err := w.a.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0] != (contacts.Group{ID: "Clients", Name: "Clients"}) || groups[1] != (contacts.Group{ID: "fam-3", Name: "Family"}) {
		t.Errorf("groups %+v", groups)
	}
}

func TestGet(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	page, _ := w.a.List(ctx, contacts.Query{Text: "ann"})
	got, err := w.a.Get(ctx, page.Contacts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Ann Lee" || len(got.Groups) != 1 || got.Groups[0] != "fam-3" || got.Version != page.Contacts[0].Version {
		t.Errorf("get %+v", got)
	}
	for name, id := range map[string]contacts.ContactID{
		"garbage":   "!!",
		"elsewhere": mustID(t, "/alice/contacts/shared/x.vcf", "x"),
		"absolute":  mustID(t, "https://evil.test/alice/contacts/card/bob.vcf", "bob-1"),
		"missing":   mustID(t, w.book+"nobody.vcf", "nobody"),
		"other uid": mustID(t, w.book+"bob.vcf", "ann-2"),
		"a group":   mustID(t, w.book+"family.vcf", "fam-3"),
	} {
		if _, err := w.a.Get(ctx, id); !errors.Is(err, contacts.ErrContactNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A card without UID is named by its href.
	w.srv.Put(w.book+"nouid.vcf", "BEGIN:VCARD\nVERSION:3.0\nFN:No UID\nEND:VCARD\n")
	if c, err := w.a.Get(ctx, mustID(t, w.book+"nouid.vcf", w.book+"nouid.vcf")); err != nil || c.DisplayName != "No UID" {
		t.Errorf("no uid: %+v %v", c, err)
	}
}

func mustID(t *testing.T, parts ...string) contacts.ContactID {
	t.Helper()
	id, err := contacts.EncodeID(1, parts...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func ptr[T any](v T) *T { return &v }

func TestCreateAndUpdate(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	id, err := w.a.Create(ctx, contacts.Draft{GivenName: "Carl", FamilyName: "Diaz", Emails: []contacts.Email{{Address: "carl@diaz.test", Label: contacts.LabelHome}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := w.a.Get(ctx, id)
	if err != nil || c.DisplayName != "Carl Diaz" || c.Emails[0].Address != "carl@diaz.test" {
		t.Fatalf("created %+v %v", c, err)
	}
	var created string
	for _, p := range w.srv.Objects(w.book) {
		if raw, _ := w.srv.Object(p); strings.Contains(raw, "Carl Diaz") {
			created = raw
		}
	}
	if !strings.Contains(created, "VERSION:4.0") || !strings.Contains(created, "UID:urn:uuid:") {
		t.Errorf("the new card %s", created)
	}

	page, _ := w.a.List(ctx, contacts.Query{Text: "bob"})
	b := page.Contacts[0]
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Buyer")}, b.Version); err != nil {
		t.Fatal(err)
	}
	raw, _ := w.srv.Object(w.book + "bob.vcf")
	if !strings.Contains(raw, "VERSION:3.0") || !strings.Contains(raw, "TITLE:Buyer") || !strings.Contains(raw, "PHOTO") || !strings.Contains(raw, "CATEGORIES:Clients") {
		t.Errorf("updated %s", raw)
	}
	// The version read before the update is stale now.
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Again")}, b.Version); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("stale version: %v", err)
	}
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Again")}, ""); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("no version: %v", err)
	}
	fresh, _ := w.a.Get(ctx, b.ID)
	if err := w.a.Update(ctx, b.ID, contacts.Patch{Birthday: ptr("never")}, fresh.Version); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("invalid birthday: %v", err)
	}
	if _, err := w.a.Create(ctx, contacts.Draft{}); !errors.Is(err, contacts.ErrInvalidContact) {
		t.Errorf("an empty draft: %v", err)
	}
	for _, r := range w.srv.Requests() {
		if r.Method == http.MethodPut && r.IfMatch == "" && r.IfNoneMatch == "" {
			t.Errorf("an unconditional write %+v", r)
		}
	}
}

// changing is a server that changes the card between the read and the
// write of an update.
func TestUpdateOfACardChangedMeanwhileIsRefused(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	page, _ := w.a.List(ctx, contacts.Query{Text: "bob"})
	b := page.Contacts[0]
	w.srv.Put(w.book+"bob.vcf", strings.Replace(bob, "FN:Bob Martin", "FN:Bob M.", 1))
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Buyer")}, b.Version); !errors.Is(err, contacts.ErrContactChanged) {
		t.Fatalf("changed: %v", err)
	}
	if raw, _ := w.srv.Object(w.book + "bob.vcf"); !strings.Contains(raw, "FN:Bob M.") || strings.Contains(raw, "TITLE") {
		t.Errorf("overwritten %s", raw)
	}
}

func TestReadOnlyAddressBook(t *testing.T) {
	w := newWorld(t)
	shared := carddavtest.Home + "shared/"
	w.srv.Put(shared+"x.vcf", ann)
	a, err := carddav.New(account(t, w.srv.URL, shared), password("s3cret"), w.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := a.Create(ctx, contacts.Draft{DisplayName: "X"}); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("create: %v", err)
	}
	page, err := a.List(ctx, contacts.Query{})
	if err != nil || len(page.Contacts) != 1 {
		t.Fatalf("list %+v %v", page, err)
	}
	if err := a.Update(ctx, page.Contacts[0].ID, contacts.Patch{Nickname: ptr("x")}, ""); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("update: %v", err)
	}
	gone, _ := carddav.New(account(t, w.srv.URL, "/alice/contacts/gone/"), password("s3cret"), w.opts()...)
	if _, err := gone.List(ctx, contacts.Query{}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("an address book the server no longer has: %v", err)
	}
}

func TestTLSRequired(t *testing.T) {
	w := newWorld(t)
	if _, err := carddav.New(account(t, "http://"+strings.TrimPrefix(w.srv.URL, "https://"), w.book), password("s3cret")); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("http: %v", err)
	}
	r := contacts.ConnectRequest{AccountID: "dav", Config: account(t, "http://dav.example.test", "").Config}
	if err := carddav.Check(context.Background(), r); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("check: %v", err)
	}
	if _, err := carddav.Connect(w.opts()...)(context.Background(), r); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("connect: %v", err)
	}
	for _, cfg := range []string{`{"url":"https://"}`, `{"url":"https://u:p@dav.test/"}`, `{"url":"%%"}`, `{`} {
		r.Config = json.RawMessage(cfg)
		if err := carddav.Check(context.Background(), r); !errors.Is(err, contacts.ErrInvalidAccount) {
			t.Errorf("%s: %v", cfg, err)
		}
	}
	if len(w.srv.Requests()) != 0 {
		t.Errorf("the server received %+v", w.srv.Requests())
	}
	// A redirection to http:// is never followed.
	w.srv.Redirects["/"] = "http://" + strings.TrimPrefix(w.srv.URL, "https://") + "/"
	a := w.adapter(t, w.srv.URL, "s3cret")
	if _, err := a.Groups(context.Background()); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("redirect: %v", err)
	}
}

func TestAuthAndTransportErrors(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if _, err := w.adapter(t, w.srv.URL, "wrong").Groups(ctx); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Fatalf("wrong password: %v", err)
	}
	noPassword, _ := carddav.New(account(t, w.srv.URL, w.book), secrets{}, w.opts()...)
	if _, err := noPassword.List(ctx, contacts.Query{}); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Fatalf("no password: %v", err)
	}
	noKeychain, _ := carddav.New(account(t, w.srv.URL, w.book), nil, w.opts()...)
	if _, err := noKeychain.List(ctx, contacts.Query{}); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Fatalf("no keychain: %v", err)
	}
	// The default client does not trust the test certificate.
	untrusted, _ := carddav.New(account(t, w.srv.URL, w.book), password("s3cret"), carddav.WithLookup(nil))
	if _, err := untrusted.Groups(ctx); !errors.Is(err, contacts.ErrTLS) {
		t.Fatalf("untrusted: %v", err)
	}
	closed := carddavtest.New("alice", "s3cret")
	closed.Close()
	if _, err := w.adapter(t, closed.URL, "s3cret").Groups(ctx); !errors.Is(err, contacts.ErrUnreachable) {
		t.Fatalf("closed: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.adapter(t, w.srv.URL, "s3cret").Groups(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if code := contacts.ErrorCode("dav", contacts.ErrTLSRequired); code == nil || code.Code != "contacts.tls_required" || code.Params["account"] != "dav" {
		t.Errorf("code %+v", code)
	}
}

func TestDiscovery(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	// A path of the server that is no principal: the well-known URI.
	if page, err := w.adapter(t, w.srv.URL+"/somewhere/", "s3cret").List(ctx, contacts.Query{}); err != nil || len(page.Contacts) != 2 {
		t.Fatalf("well-known: %+v %v", page, err)
	}
	// A server with no CardDAV there: the SRV record's context URL.
	plain := carddavtest.New("alice", "s3cret")
	t.Cleanup(plain.Close)
	plain.Redirects["/.well-known/carddav"] = "/nothing/here/at/all/"
	plain.Redirects["/somewhere/"] = "/nothing/here/at/all/"
	looked := ""
	opts := append(w.opts(), carddav.WithLookup(func(_ context.Context, domain string) (string, error) {
		looked = domain
		return w.srv.URL + "/", nil
	}))
	srv, _ := carddav.New(account(t, plain.URL+"/somewhere/", w.book), password("s3cret"), opts...)
	if page, err := srv.List(ctx, contacts.Query{}); err != nil || len(page.Contacts) != 2 || looked == "" {
		t.Fatalf("srv: %+v %v %q", page, err, looked)
	}
	// An SRV record to http:// is refused.
	opts = append(w.opts(), carddav.WithLookup(func(context.Context, string) (string, error) { return "http://dav.example.test/", nil }))
	insecure, _ := carddav.New(account(t, plain.URL+"/somewhere/", w.book), password("s3cret"), opts...)
	if _, err := insecure.Groups(ctx); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("srv http: %v", err)
	}
	// Nothing found.
	none, _ := carddav.New(account(t, plain.URL+"/somewhere/", w.book), password("s3cret"), w.opts()...)
	if _, err := none.Groups(ctx); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Fatalf("nothing: %v", err)
	}
}

func TestConnect(t *testing.T) {
	w := newWorld(t)
	r := contacts.ConnectRequest{
		AccountID: "dav", Kind: contacts.KindCardDAV,
		Config:  json.RawMessage(`{"url":"` + w.srv.URL + `","username":"alice"}`),
		Secrets: password("s3cret"),
	}
	ids, err := carddav.Connect(w.opts()...)(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Address != "Contacts" || string(ids[0].Config["addressBook"]) != `"`+w.book+`"` {
		t.Fatalf("identities %+v", ids)
	}
	// Two address books of the same name are told apart by their path.
	w.srv.AddBook("card2", "Contacts", false)
	if ids, _ := carddav.Connect(w.opts()...)(context.Background(), r); len(ids) != 2 || !strings.Contains(ids[0].Address, "(") {
		t.Errorf("identities %+v", ids)
	}
	r.Secrets = password("wrong")
	if _, err := carddav.Connect(w.opts()...)(context.Background(), r); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Fatalf("wrong password: %v", err)
	}
	// Only read-only address books: all of them are offered.
	ro := carddavtest.New("alice", "s3cret")
	t.Cleanup(ro.Close)
	ro.AddBook("shared", "", true)
	r.Secrets = password("s3cret")
	r.Config = json.RawMessage(`{"url":"` + ro.URL + `","username":"alice"}`)
	ids, err = carddav.Connect(carddav.WithHTTPClient(ro.Client()), carddav.WithLookup(nil))(context.Background(), r)
	if err != nil || len(ids) != 1 || ids[0].Address != "shared" {
		t.Fatalf("read-only %+v %v", ids, err)
	}
	empty := carddavtest.New("alice", "s3cret")
	t.Cleanup(empty.Close)
	r.Config = json.RawMessage(`{"url":"` + empty.URL + `","username":"alice"}`)
	if _, err := carddav.Connect(carddav.WithHTTPClient(empty.Client()), carddav.WithLookup(nil))(context.Background(), r); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Fatalf("no address book: %v", err)
	}
}

func TestRedirectedWritesNeverSucceed(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	b, err := w.a.Get(ctx, mustID(t, w.book+"bob.vcf", "bob-1"))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := w.srv.Object(w.book + "bob.vcf")
	// Go would resend the PUT as a GET of ann.vcf, answered 200.
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther} {
		w.srv.Redirect(w.book+"bob.vcf", w.book+"ann.vcf", status, http.MethodPut)
		if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Buyer")}, b.Version); err == nil {
			t.Errorf("%d: a redirected write succeeded", status)
		}
	}
	if after, _ := w.srv.Object(w.book + "bob.vcf"); after != before {
		t.Errorf("written %s", after)
	}
	for _, r := range w.srv.Requests() {
		if r.Method == http.MethodGet && r.Path == w.book+"ann.vcf" {
			t.Errorf("a write followed as a GET: %+v", r)
		}
	}
}

func TestDiscoveryFollowsMovedPermanently(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	// Nextcloud: /.well-known/carddav is a 301 to the DAV root.
	w.srv.Redirect("/.well-known/carddav", carddavtest.Principal, http.StatusMovedPermanently)
	if page, err := w.adapter(t, w.srv.URL+"/.well-known/carddav", "s3cret").List(ctx, contacts.Query{}); err != nil || len(page.Contacts) != 2 {
		t.Fatalf("301: %+v %v", page, err)
	}
	// A 301 to another host: the home set and the address books are
	// asked of that host.
	front := carddavtest.New("alice", "s3cret")
	t.Cleanup(front.Close)
	front.Redirect("/", w.srv.URL+carddavtest.Principal, http.StatusMovedPermanently)
	front.Redirect("/.well-known/carddav", w.srv.URL+carddavtest.Principal, http.StatusMovedPermanently)
	a, err := carddav.New(account(t, front.URL+"/", w.book), password("s3cret"), w.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	if page, err := a.List(ctx, contacts.Query{}); err != nil || len(page.Contacts) != 2 {
		t.Fatalf("cross-host 301: %+v %v", page, err)
	}
	for _, r := range front.Requests() {
		if r.Path != "/" {
			t.Errorf("the first host was asked %+v", r)
		}
	}
	// Followed with the same method, never as a GET.
	for _, r := range w.srv.Requests() {
		if r.Method == http.MethodGet {
			t.Errorf("a discovery request became %+v", r)
		}
	}
	// A 301 to http:// is never followed.
	w.srv.Redirect("/", "http://"+strings.TrimPrefix(w.srv.URL, "https://")+"/", http.StatusMovedPermanently)
	if _, err := w.adapter(t, w.srv.URL, "s3cret").Groups(ctx); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Fatalf("301 to http: %v", err)
	}
	// A loop of 301 ends.
	loop := carddavtest.New("alice", "s3cret")
	t.Cleanup(loop.Close)
	loop.Redirect("/", "/", http.StatusMovedPermanently)
	loop.Redirect("/.well-known/carddav", "/.well-known/carddav", http.StatusMovedPermanently)
	if _, err := w.adapter(t, loop.URL, "s3cret").Groups(ctx); err == nil {
		t.Fatal("a redirection loop")
	}
}

func TestWeakETags(t *testing.T) {
	w := newWorld(t)
	w.srv.WeakETags = true
	ctx := context.Background()
	page, err := w.a.List(ctx, contacts.Query{Text: "bob"})
	if err != nil || len(page.Contacts) != 1 {
		t.Fatalf("list %+v %v", page, err)
	}
	b := page.Contacts[0]
	got, err := w.a.Get(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Version, `W/"`) || got.Version != b.Version {
		t.Fatalf("versions %q %q", got.Version, b.Version)
	}
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Buyer")}, got.Version); err != nil {
		t.Fatal(err)
	}
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Again")}, got.Version); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("stale weak version: %v", err)
	}
	if _, err := w.a.Create(ctx, contacts.Draft{DisplayName: "Weak"}); err != nil {
		t.Errorf("create: %v", err)
	}
}

func TestUpdateWithoutETagOnRead(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	page, _ := w.a.List(ctx, contacts.Query{Text: "bob"})
	b := page.Contacts[0]
	w.srv.NoETagOnGet = true
	// The prepared version is sent as If-Match.
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Buyer")}, b.Version); err != nil {
		t.Fatal(err)
	}
	if raw, _ := w.srv.Object(w.book + "bob.vcf"); !strings.Contains(raw, "TITLE:Buyer") {
		t.Errorf("not written %s", raw)
	}
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Again")}, b.Version); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("stale version: %v", err)
	}
	if err := w.a.Update(ctx, b.ID, contacts.Patch{JobTitle: ptr("Again")}, ""); !errors.Is(err, contacts.ErrContactChanged) {
		t.Errorf("no version: %v", err)
	}
}

// An iCloud card keeps, through an update, the lines the patch leaves.
func TestUpdateKeepsTheLinesThePatchLeaves(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.srv.Put(w.book+"icloud.vcf", "BEGIN:VCARD\nVERSION:3.0\nUID:ic-1\nFN:Ines Cloud\n"+
		`ORG:Foo\;Bar;Sales`+"\n"+`item1.URL;type=pref:http\://ines.test`+"\nitem1.X-ABLabel:_$!<HomePage>!$_\n"+
		"CATEGORIES:Clients,Fair\nEND:VCARD\n")
	id := mustID(t, w.book+"icloud.vcf", "ic-1")
	c, err := w.a.Get(ctx, id)
	if err != nil || len(c.URLs) != 1 || c.URLs[0] != "http://ines.test" || c.Organization != "Foo;Bar" {
		t.Fatalf("read %+v %v", c, err)
	}
	if err := w.a.Update(ctx, id, contacts.Patch{JobTitle: ptr("Buyer")}, c.Version); err != nil {
		t.Fatal(err)
	}
	raw, _ := w.srv.Object(w.book + "icloud.vcf")
	for _, line := range []string{`ORG:Foo\;Bar;Sales`, `item1.URL;type=pref:http\://ines.test`, "CATEGORIES:Clients,Fair", "TITLE:Buyer"} {
		if !strings.Contains(raw, line+"\r\n") {
			t.Errorf("no %q in\n%s", line, raw)
		}
	}
	if strings.Contains(raw, `\\`) {
		t.Errorf("escaped twice\n%s", raw)
	}
}
