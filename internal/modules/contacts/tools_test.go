package contacts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// memBook is one account's contacts in memory: a ContactBook and a
// ContactEditor. A write checks the version, as If-Match.
type memBook struct {
	groups   []contacts.Group
	people   []contacts.Contact
	err      error
	groupErr error
	block    chan struct{} // Get waits on it when set
	capped   bool          // List read MaxRead contacts
	created  []contacts.Draft
	updated  []contacts.Patch
}

func (m *memBook) Groups(context.Context) ([]contacts.Group, error) {
	if m.groupErr != nil {
		return nil, m.groupErr
	}
	return m.groups, m.err
}

func (m *memBook) List(_ context.Context, q contacts.Query) (contacts.Page, error) {
	if m.err != nil {
		return contacts.Page{}, m.err
	}
	return contacts.Select(m.people, q, m.capped), nil
}

func (m *memBook) Get(_ context.Context, id contacts.ContactID) (contacts.Contact, error) {
	if m.block != nil {
		<-m.block
	}
	if m.err != nil {
		return contacts.Contact{}, m.err
	}
	for _, c := range m.people {
		if c.ID == id {
			return c, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}

func (m *memBook) Create(_ context.Context, d contacts.Draft) (contacts.ContactID, error) {
	m.created = append(m.created, d)
	return "new", nil
}

func (m *memBook) Update(_ context.Context, _ contacts.ContactID, p contacts.Patch, version string) error {
	if version != "v1" {
		return fmt.Errorf("%w: 412", contacts.ErrContactChanged)
	}
	m.updated = append(m.updated, p)
	return nil
}

const stamp = "aaaaaaaaaaaaaaaa"

// deps are deps of the books given, by account id: each a google account
// (writable), or a microsoft one (read-only: no editor wired) when its id
// starts with "ro".
func deps(books map[string]*memBook) contacts.Deps {
	accounts := map[string]ports.AccountConfig{}
	for id := range books {
		kind, cfg := contacts.KindGoogle, fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test"}`, id, id)
		if strings.HasPrefix(id, "ro") {
			kind, cfg = contacts.KindMicrosoft, fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test","clientId":"app"}`, id, id)
		}
		accounts[id] = ports.AccountConfig{Kind: kind, Stamp: stamp, Config: json.RawMessage(cfg)}
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
	open := func(acc contacts.Account) (contacts.ContactBook, error) { return books[acc.ID], nil }
	return contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Open:     map[string]func(contacts.Account) (contacts.ContactBook, error){contacts.KindGoogle: open, contacts.KindMicrosoft: open},
		OpenEditor: map[string]func(contacts.Account) (contacts.ContactEditor, error){contacts.KindGoogle: func(acc contacts.Account) (contacts.ContactEditor, error) {
			return books[acc.ID], nil
		}},
	}
}

func tool(t *testing.T, d contacts.Deps, name string) command.Handler {
	t.Helper()
	for _, h := range contacts.Tools(d) {
		if h.Spec().Name == name {
			return h
		}
	}
	t.Fatalf("no tool %s", name)
	return nil
}

func run(t *testing.T, d contacts.Deps, name, args string) (string, error) {
	t.Helper()
	out, err := tool(t, d, name).Run(context.Background(), json.RawMessage(args))
	return out.Text, err
}

func prepare(t *testing.T, d contacts.Deps, name, args string) (command.Prepared, error) {
	t.Helper()
	p, ok := tool(t, d, name).(command.Preparer)
	if !ok {
		t.Fatalf("%s is not prepared", name)
	}
	return p.Prepare(context.Background(), json.RawMessage(args))
}

func codeOf(err error) string {
	var coded *errcode.Error
	if errors.As(err, &coded) {
		return string(coded.Code)
	}
	return ""
}

func work() *memBook {
	return &memBook{
		groups: []contacts.Group{{ID: "g1", Name: "Family"}},
		people: []contacts.Contact{
			{ID: "c1", Version: "v1", DisplayName: "Zoé Martin", Emails: []contacts.Email{{Address: "Zoe@Example.test", Label: contacts.LabelHome}}, Groups: []string{"g1"}, Notes: strings.Repeat("n", contacts.MaxNotesChars+5)},
			{ID: "c2", Version: "v1", DisplayName: "Ana Lima", Organization: "Acme", Phones: []contacts.Phone{{Number: "06 12 34 56 78", Label: contacts.LabelMobile}}},
		},
	}
}

func TestSpecs(t *testing.T) {
	d := deps(map[string]*memBook{"work": work()})
	for _, h := range contacts.Tools(d) {
		s := h.Spec()
		var schema map[string]any
		if err := json.Unmarshal(s.InputSchema, &schema); err != nil {
			t.Errorf("%s: schema %v", s.Name, err)
		}
		if _, err := schemaform.Compile(s.Name, s.InputSchema); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
		e := h.Effects()
		write := s.Name == contacts.ToolCreate || s.Name == contacts.ToolUpdate
		switch {
		case write && (e.Output != command.Trusted || s.View != contacts.ViewContact || s.OnceOnly):
			t.Errorf("%s: %+v %+v", s.Name, e, s)
		case !write && (e.Output != command.Untrusted || e.Source != ports.SourceContacts || e.Impact != command.ReadOnly):
			t.Errorf("%s: %+v", s.Name, e)
		}
	}
	if len(contacts.DefaultRules) != 3 {
		t.Errorf("rules %+v", contacts.DefaultRules)
	}
}

type listed struct {
	Contacts []struct {
		ID, Account, Name, Organization string
		Emails, Phones, Groups          []string
	}
	Groups []struct{ ID, Account, Name string }
	Errors []struct{ Account, Error string }
	Limits *struct {
		Limit     int
		Truncated bool
	}
}

func decode(t *testing.T, text string) listed {
	t.Helper()
	var l listed
	if err := json.Unmarshal([]byte(text), &l); err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return l
}

func TestListMergesTheAccountsByName(t *testing.T) {
	home := &memBook{people: []contacts.Contact{{ID: "h1", DisplayName: "Bruno"}}}
	down := &memBook{err: fmt.Errorf("%w: refused", contacts.ErrUnreachable)}
	d := deps(map[string]*memBook{"work": work(), "home": home, "club": down})
	text, err := run(t, d, contacts.ToolList, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	l := decode(t, text)
	var names []string
	for _, c := range l.Contacts {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"Ana Lima", "Bruno", "Zoé Martin"}) {
		t.Errorf("names %v", names)
	}
	if l.Contacts[2].ID != "work."+stamp+":c1" || !slices.Equal(l.Contacts[2].Groups, []string{"work." + stamp + ":g1"}) ||
		!slices.Equal(l.Contacts[2].Emails, []string{"Zoe@Example.test"}) {
		t.Errorf("contact %+v", l.Contacts[2])
	}
	if len(l.Groups) != 1 || l.Groups[0].ID != "work."+stamp+":g1" || l.Groups[0].Name != "Family" {
		t.Errorf("groups %+v", l.Groups)
	}
	if len(l.Errors) != 1 || l.Errors[0].Account != "club" || l.Errors[0].Error != string(errcode.ContactsUnreachable) {
		t.Errorf("errors %+v", l.Errors)
	}
	if l.Limits != nil {
		t.Errorf("limits %+v", l.Limits)
	}

	// A limit cuts, and says so.
	text, err = run(t, d, contacts.ToolList, `{"limit": 1}`)
	if err != nil {
		t.Fatal(err)
	}
	if l := decode(t, text); len(l.Contacts) != 1 || l.Limits == nil || !l.Limits.Truncated || l.Limits.Limit != 1 {
		t.Errorf("cut %s", text)
	}
	// A named account that fails fails the call.
	if _, err := run(t, d, contacts.ToolList, `{"account": "club"}`); codeOf(err) != string(errcode.ContactsUnreachable) {
		t.Errorf("club: %v", err)
	}
}

func TestListOfAGroup(t *testing.T) {
	d := deps(map[string]*memBook{"work": work(), "home": {}})
	text, err := run(t, d, contacts.ToolList, `{"group": "work.`+stamp+`:g1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if l := decode(t, text); len(l.Contacts) != 1 || l.Contacts[0].Name != "Zoé Martin" {
		t.Errorf("group %s", text)
	}
	for args, code := range map[string]string{
		`{"group": "work.bbbbbbbbbbbbbbbb:g1"}`:                 string(errcode.ContactsUnknownAccount),
		`{"group": "work.` + stamp + `:g1", "account": "home"}`: "",
		`{"group": "nope"}`:                                     "",
		`{"limit": 201}`:                                        "",
	} {
		_, err := run(t, d, contacts.ToolList, args)
		if !errors.Is(err, command.ErrInvalidArgs) || codeOf(err) != code {
			t.Errorf("%s: %v (%s)", args, err, codeOf(err))
		}
	}
}

func TestEveryAccountFailingFailsTheCall(t *testing.T) {
	d := deps(map[string]*memBook{"club": {err: errors.New("boom: secret server text")}})
	_, err := run(t, d, contacts.ToolList, `{}`)
	if err == nil || strings.Contains(err.Error(), "secret") || codeOf(err) != "" {
		t.Errorf("err %v", err)
	}
	if _, err := run(t, contacts.Deps{}, contacts.ToolList, `{}`); codeOf(err) != string(errcode.ContactsNoAccount) {
		t.Errorf("no account: %v", err)
	}
	if _, err := run(t, d, contacts.ToolList, `[`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("bad json: %v", err)
	}
}

func TestSearch(t *testing.T) {
	d := deps(map[string]*memBook{"work": work()})
	for text, want := range map[string]string{"zoe": "Zoé Martin", "0612": "Ana Lima", "acme": "Ana Lima"} {
		out, err := run(t, d, contacts.ToolSearch, fmt.Sprintf(`{"text": %q}`, text))
		if err != nil {
			t.Fatal(err)
		}
		l := decode(t, out)
		if len(l.Contacts) != 1 || l.Contacts[0].Name != want || l.Groups != nil {
			t.Errorf("%s: %s", text, out)
		}
	}
	for _, args := range []string{`{"text": "  "}`, `{"text": "a", "limit": 51}`, `[`} {
		if _, err := run(t, d, contacts.ToolSearch, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestRead(t *testing.T) {
	b := work()
	b.people[0].Addresses = []contacts.Address{{City: "Lyon", Label: contacts.LabelHome}}
	b.people[0].URLs = []string{"https://zoe.example.test"}
	b.people[0].Birthday = "--03-14"
	d := deps(map[string]*memBook{"work": b})
	text, err := run(t, d, contacts.ToolRead, `{"id": "work.`+stamp+`:c1"}`)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Contact struct {
			ID, Name, Birthday, Notes string
			NotesTruncated            bool
			Emails                    []struct{ Address, Label string }
			Addresses                 []struct{ City, Label string }
			Groups                    []struct{ ID, Name string }
		}
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	c := out.Contact
	if c.Name != "Zoé Martin" || c.Birthday != "--03-14" || !c.NotesTruncated || len([]rune(c.Notes)) != contacts.MaxNotesChars ||
		len(c.Emails) != 1 || c.Emails[0].Label != "home" || len(c.Addresses) != 1 || c.Addresses[0].City != "Lyon" ||
		len(c.Groups) != 1 || c.Groups[0].Name != "Family" {
		t.Errorf("read %s", text)
	}
	// The groups failing leave their ids.
	b.groupErr = contacts.ErrUnreachable
	if text, err := run(t, d, contacts.ToolRead, `{"id": "work.`+stamp+`:c1"}`); err != nil || !strings.Contains(text, `"groups":[{"id":"work.`+stamp+`:g1","account":"work","name":""}]`) {
		t.Errorf("groups unnamed: %s %v", text, err)
	}
	for args, code := range map[string]string{
		`{"id": "work.` + stamp + `:zz"}`:  string(errcode.ContactsContactNotFound),
		`{"id": "other.` + stamp + `:c1"}`: string(errcode.ContactsUnknownAccount),
		`{"id": "nope"}`:                   "",
	} {
		if _, err := run(t, d, contacts.ToolRead, args); !errors.Is(err, command.ErrInvalidArgs) || codeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := run(t, d, contacts.ToolRead, `[`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("bad json: %v", err)
	}
}

func TestCreateInTheOnlyWritableAccount(t *testing.T) {
	b := work()
	d := deps(map[string]*memBook{"work": b, "ro_shared": {}})
	args := `{"displayName": "  Léa` + "\u202e" + ` Roy ", "emails": [{"address": "lea@example.test", "label": "work"}], "phones": [{"number": "+33 6 00"}], ` +
		`"addresses": [{"city": "Paris"}], "urls": ["https://lea.test", " "], "birthday": "1990-02-03", "notes": "hi"}`
	p, err := prepare(t, d, contacts.ToolCreate, args)
	if err != nil {
		t.Fatal(err)
	}
	if p.Details[contacts.DetailName] != "Léa Roy" || p.Details[contacts.DetailAccount] != "work" ||
		p.Details[contacts.DetailFields] != "displayName, emails, phones, addresses, birthday, urls, notes" {
		t.Errorf("details %v", p.Details)
	}
	text, err := tool(t, d, contacts.ToolCreate).Run(context.Background(), p.Args)
	if err != nil {
		t.Fatal(err)
	}
	if text.Text != `{"created":true,"id":"work.`+stamp+`:new","account":"work"}` {
		t.Errorf("output %s", text.Text)
	}
	if len(b.created) != 1 {
		t.Fatalf("created %+v", b.created)
	}
	got := b.created[0]
	if got.DisplayName != "Léa\u202e Roy" || got.Emails[0].Label != contacts.LabelWork || got.Phones[0].Label != contacts.LabelOther ||
		!slices.Equal(got.URLs, []string{"https://lea.test"}) || got.Birthday != "1990-02-03" || got.Addresses[0].City != "Paris" {
		t.Errorf("draft %+v", got)
	}
}

func TestCreateRefusals(t *testing.T) {
	two := deps(map[string]*memBook{"work": work(), "home": {}})
	readOnly := deps(map[string]*memBook{"ro_a": {}, "ro_b": {}})
	for _, c := range []struct {
		d       contacts.Deps
		args    string
		code    string
		invalid bool
	}{
		{two, `{"displayName": "Léa"}`, string(errcode.ContactsAccountRequired), true},
		{two, `{"displayName": "Léa", "account": "nope"}`, string(errcode.ContactsUnknownAccount), true},
		{readOnly, `{"displayName": "Léa"}`, string(errcode.ContactsReadOnly), false},
		{readOnly, `{"displayName": "Léa", "account": "ro_a"}`, string(errcode.ContactsReadOnly), false},
		{two, `{"notes": "no name"}`, "", true},
		{two, `{"displayName": "Léa", "birthday": "1990-02-30"}`, "", true},
		{two, `{"displayName": "Léa", "emails": [{"address": "nope"}]}`, "", true},
		{two, `{"displayName": "Léa", "phones": [{"number": " "}]}`, "", true},
		{contacts.Deps{}, `{"displayName": "Léa"}`, string(errcode.ContactsNoAccount), false},
		{two, `[`, "", true},
	} {
		_, err := prepare(t, c.d, contacts.ToolCreate, c.args)
		if err == nil || codeOf(err) != c.code || errors.Is(err, command.ErrInvalidArgs) != c.invalid {
			t.Errorf("%s: %v (%s)", c.args, err, codeOf(err))
		}
	}
	var coded *errcode.Error
	if _, err := prepare(t, readOnly, contacts.ToolCreate, `{"displayName": "Léa"}`); !errors.As(err, &coded) || coded.Params["account"] != "ro_a, ro_b" {
		t.Errorf("read-only accounts named: %v", err)
	}
	// Run without the prepared account.
	if _, err := run(t, two, contacts.ToolCreate, `{"displayName": "Léa"}`); codeOf(err) != string(errcode.ContactsAccountRequired) {
		t.Errorf("run: %v", err)
	}
	if _, err := run(t, two, contacts.ToolCreate, `{"notes": "x", "account": "work"}`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("run: %v", err)
	}
	if _, err := run(t, readOnly, contacts.ToolCreate, `{"displayName": "Léa", "account": "ro_a"}`); codeOf(err) != string(errcode.ContactsReadOnly) {
		t.Errorf("run: %v", err)
	}
	if _, err := run(t, two, contacts.ToolCreate, `[`); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("run: %v", err)
	}
}

func TestUpdateIsPreparedThenWrittenAtItsVersion(t *testing.T) {
	b := work()
	d := deps(map[string]*memBook{"work": b})
	p, err := prepare(t, d, contacts.ToolUpdate, `{"id": "work.`+stamp+`:c2", "jobTitle": "CTO", "emails": []}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Details[contacts.DetailName] != "Ana Lima" || p.Details[contacts.DetailFields] != "jobTitle, emails" {
		t.Errorf("details %v", p.Details)
	}
	var args struct{ ID, Account, Version string }
	_ = json.Unmarshal(p.Args, &args)
	if args.Account != "work" || args.Version != "v1" || args.ID != "work."+stamp+":c2" {
		t.Errorf("prepared %s", p.Args)
	}
	out, err := tool(t, d, contacts.ToolUpdate).Run(context.Background(), p.Args)
	if err != nil || out.Text != `{"updated":true,"id":"work.`+stamp+`:c2"}` {
		t.Fatalf("%s %v", out.Text, err)
	}
	if len(b.updated) != 1 || *b.updated[0].JobTitle != "CTO" || b.updated[0].Emails == nil || len(*b.updated[0].Emails) != 0 || b.updated[0].Phones != nil {
		t.Errorf("patch %+v", b.updated)
	}
	// A contact changed since is never overwritten.
	stale := strings.Replace(string(p.Args), `"version":"v1"`, `"version":"v0"`, 1)
	if _, err := run(t, d, contacts.ToolUpdate, stale); codeOf(err) != string(errcode.ContactsContactChanged) || errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("stale: %v", err)
	}
	// The account must be the contact's.
	other := strings.Replace(string(p.Args), `"account":"work"`, `"account":"home"`, 1)
	if _, err := run(t, d, contacts.ToolUpdate, other); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("other account: %v", err)
	}
}

func TestUpdateRefusals(t *testing.T) {
	d := deps(map[string]*memBook{"work": work(), "ro_shared": {people: []contacts.Contact{{ID: "s1", DisplayName: "Sam"}}}})
	for args, code := range map[string]string{
		`{"id": "work.` + stamp + `:c2"}`:                               "",
		`{"id": "work.` + stamp + `:c2", "notes": "x", "version": "v"}`: "",
		`{"id": "work.` + stamp + `:c2", "notes": "x", "account": "w"}`: "",
		`{"id": "work.` + stamp + `:zz", "notes": "x"}`:                 string(errcode.ContactsContactNotFound),
		`{"id": "work.bbbbbbbbbbbbbbbb:c2", "notes": "x"}`:              string(errcode.ContactsUnknownAccount),
		`{"id": "x", "notes": "x"}`:                                     "",
		`{"id": "work.` + stamp + `:c2", "birthday": "march"}`:          "",
		`[`: "",
	} {
		if _, err := prepare(t, d, contacts.ToolUpdate, args); !errors.Is(err, command.ErrInvalidArgs) || codeOf(err) != code {
			t.Errorf("%s: %v (%s)", args, err, codeOf(err))
		}
	}
	var coded *errcode.Error
	_, err := prepare(t, d, contacts.ToolUpdate, `{"id": "ro_shared.`+stamp+`:s1", "notes": "x"}`)
	if !errors.As(err, &coded) || coded.Code != errcode.ContactsReadOnly || coded.Params["account"] != "ro_shared" {
		t.Errorf("read-only: %v", err)
	}
	for _, args := range []string{`{"id": "x", "notes": "x"}`, `{"id": "work.` + stamp + `:c2"}`, `[`} {
		if _, err := run(t, d, contacts.ToolUpdate, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("run %s: %v", args, err)
		}
	}
	if _, err := run(t, d, contacts.ToolUpdate, `{"id": "ro_shared.`+stamp+`:s1", "account": "ro_shared", "notes": "x"}`); codeOf(err) != string(errcode.ContactsReadOnly) {
		t.Errorf("run read-only: %v", err)
	}
}

func TestTheLookupIsBounded(t *testing.T) {
	if contacts.LookupTimeout != 15*time.Second {
		t.Errorf("timeout %v", contacts.LookupTimeout)
	}
	b := work()
	b.block = make(chan struct{})
	defer close(b.block)
	d := deps(map[string]*memBook{"work": b})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	h, _ := tool(t, d, contacts.ToolUpdate).(command.Preparer)
	_, err := h.Prepare(ctx, json.RawMessage(`{"id": "work.`+stamp+`:c2", "notes": "x"}`))
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(fmt.Sprint(err), "deadline") {
		t.Errorf("err %v", err)
	}
}

func TestDirectoryResolvesAddresses(t *testing.T) {
	b := work()
	b.people[0].Emails = append(b.people[0].Emails, contacts.Email{Address: " zoe@example.test "}, contacts.Email{Address: "@gmail.com"},
		contacts.Email{Address: "not an address"}, contacts.Email{Address: "z2@example.test"})
	b.people = append(b.people, contacts.Contact{ID: "c3", DisplayName: "Yann", Emails: []contacts.Email{{Address: "yann@example.test"}}, Groups: []string{"g1"}})
	x := contacts.NewDirectory(deps(map[string]*memBook{"work": b}))
	got, err := x.Addresses(context.Background(), "work."+stamp+":c1")
	if err != nil || !slices.Equal(got, []string{"zoe@example.test", "z2@example.test"}) {
		t.Errorf("addresses %v %v", got, err)
	}
	all, cut, err := x.GroupAddresses(context.Background(), "work."+stamp+":g1")
	if err != nil || cut || !slices.Equal(all, []string{"yann@example.test", "zoe@example.test", "z2@example.test"}) {
		t.Errorf("group %v %v %v", all, cut, err)
	}
	if _, err := x.Addresses(context.Background(), "work."+stamp+":zz"); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, _, err := x.GroupAddresses(context.Background(), "nope"); !errors.Is(err, contacts.ErrInvalidRef) {
		t.Errorf("invalid: %v", err)
	}
	b.err = contacts.ErrAuthFailed
	if _, _, err := x.GroupAddresses(context.Background(), "work."+stamp+":g1"); !errors.Is(err, contacts.ErrAuthFailed) {
		t.Errorf("failed: %v", err)
	}
	if _, err := x.Groups(context.Background(), "nope"); !errors.Is(err, contacts.ErrUnknownAccount) {
		t.Errorf("groups: %v", err)
	}
	if _, err := x.List(context.Background(), contacts.ListQuery{Limit: -1}); !errors.Is(err, contacts.ErrInvalidQuery) {
		t.Errorf("negative: %v", err)
	}
}

func TestAccountErrorCodes(t *testing.T) {
	for err, want := range map[error]errcode.Code{
		contacts.ErrAuthFailed:      errcode.ContactsAuthFailed,
		context.DeadlineExceeded:    errcode.ContactsUnreachable,
		context.Canceled:            errcode.Cancelled,
		errors.New("boom"):          errcode.Internal,
		contacts.ErrNoAccount:       errcode.ContactsNoAccount,
		contacts.ErrAccountRequired: errcode.ContactsAccountRequired,
	} {
		if got := (contacts.AccountError{Account: "a", Err: err}).Code().Code; got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}
