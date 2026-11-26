package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeBox is a mailbox in memory, or a failing one.
type fakeBox struct {
	summaries []email.Summary
	messages  map[email.MessageID]email.Message
	headers   map[email.MessageID]email.Headers
	err       error
	// block, when set, makes Headers wait for it, ignoring its context.
	block chan struct{}

	mu       sync.Mutex
	queries  []email.Query
	searches []email.SearchQuery
}

func (b *fakeBox) List(_ context.Context, q email.Query) ([]email.Summary, error) {
	b.mu.Lock()
	b.queries = append(b.queries, q)
	b.mu.Unlock()
	if b.err != nil {
		return nil, b.err
	}
	return b.summaries[:min(q.Limit, len(b.summaries))], nil
}

func (b *fakeBox) Search(_ context.Context, q email.SearchQuery) ([]email.Summary, error) {
	b.mu.Lock()
	b.searches = append(b.searches, q)
	b.mu.Unlock()
	if b.err != nil {
		return nil, b.err
	}
	return b.summaries[:min(q.Limit, len(b.summaries))], nil
}

func (b *fakeBox) Get(_ context.Context, id email.MessageID) (email.Message, error) {
	if b.err != nil {
		return email.Message{}, b.err
	}
	m, ok := b.messages[id]
	if !ok {
		return email.Message{}, email.ErrMessageNotFound
	}
	return m, nil
}

func (b *fakeBox) Headers(_ context.Context, id email.MessageID) (email.Headers, error) {
	if b.block != nil {
		<-b.block
	}
	if b.err != nil {
		return email.Headers{}, b.err
	}
	h, ok := b.headers[id]
	if !ok {
		return email.Headers{}, email.ErrMessageNotFound
	}
	return h, nil
}

// world is a set of accounts, each with its mailbox.
type world struct {
	boxes    map[string]*fakeBox
	invalid  []string // accounts configured with an invalid config
	disabled bool
	opened   []email.Account
	mu       sync.Mutex
}

func newWorld(boxes map[string]*fakeBox) *world { return &world{boxes: boxes} }

func (w *world) settings() ports.Settings {
	accounts := map[string]ports.AccountConfig{}
	for id := range w.boxes {
		cfg, _ := json.Marshal(map[string]any{
			"username": id + "@test", "address": id + "@mail.test",
			"imap": map[string]any{"host": id + ".test"}, "smtp": map[string]any{"host": "smtp." + id + ".test"},
		})
		accounts[id] = ports.AccountConfig{Kind: email.KindIMAPSMTP, Config: cfg}
	}
	for _, id := range w.invalid {
		accounts[id] = ports.AccountConfig{Kind: email.KindIMAPSMTP, Config: json.RawMessage(`{}`)}
	}
	return ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: !w.disabled, Accounts: accounts}}}
}

func (w *world) open(acc email.Account) (email.Mailbox, error) {
	w.mu.Lock()
	w.opened = append(w.opened, acc)
	w.mu.Unlock()
	id, _, _ := strings.Cut(acc.Host, ".")
	b, ok := w.boxes[id]
	if !ok {
		return nil, fmt.Errorf("no box %s", id)
	}
	return b, nil
}

func (w *world) deps() email.Deps {
	return email.Deps{
		Settings: w.settings,
		Open:     map[string]func(email.Account) (email.Mailbox, error){email.KindIMAPSMTP: w.open},
	}
}

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func summary(id string, hoursAgo int) email.Summary {
	return email.Summary{ID: email.MessageID(id), Subject: id, Date: t0.Add(-time.Duration(hoursAgo) * time.Hour)}
}

func subjects(p email.Page) string {
	var out []string
	for _, m := range p.Messages {
		out = append(out, m.Account+"/"+m.Subject)
	}
	return strings.Join(out, ",")
}

func TestListMergesNewestFirstAndCutsToTheLimit(t *testing.T) {
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{summary("w1", 1), summary("w2", 4)}},
		"home": {summaries: []email.Summary{summary("h1", 2), summary("h2", 3)}},
	})
	in := email.NewInbox(w.deps())
	page, err := in.List(context.Background(), email.InboxQuery{Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if got := subjects(page); got != "work/w1,home/h1,home/h2" {
		t.Errorf("page = %s", got)
	}
	if page.Errors != nil || page.AllFailed() {
		t.Errorf("errors = %+v", page.Errors)
	}
	for id, b := range w.boxes {
		if len(b.queries) != 1 || b.queries[0].Limit != 3 {
			t.Errorf("%s asked %+v, want one query of limit 3", id, b.queries)
		}
	}
	// The default limit, and the account's settings decoded with defaults.
	if _, err := in.List(context.Background(), email.InboxQuery{Mailbox: "Archive"}); err != nil {
		t.Fatal(err)
	}
	if q := w.boxes["work"].queries[1]; q.Limit != email.DefaultLimit || q.Mailbox != "Archive" {
		t.Errorf("query = %+v", q)
	}
	acc := w.opened[0]
	if acc.Port != 993 || acc.Security != email.SecurityTLS || acc.Password != ports.SecretRef("module/email/accounts/"+strings.Split(acc.Host, ".")[0]+"/password") {
		t.Errorf("account = %+v", acc)
	}
}

func TestListNarrowsToOneAccount(t *testing.T) {
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{summary("w1", 1)}},
		"home": {summaries: []email.Summary{summary("h1", 2)}},
	})
	page, err := email.NewInbox(w.deps()).List(context.Background(), email.InboxQuery{Account: "home"})
	if err != nil || subjects(page) != "home/h1" || len(w.boxes["work"].queries) != 0 {
		t.Fatalf("page = %s, err %v", subjects(page), err)
	}
}

func TestListReportsFailingAccounts(t *testing.T) {
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{summary("w1", 1)}},
		"home": {err: fmt.Errorf("%w: dial tcp: refused", email.ErrUnreachable)},
	})
	page, err := email.NewInbox(w.deps()).List(context.Background(), email.InboxQuery{})
	if err != nil || subjects(page) != "work/w1" {
		t.Fatalf("page = %s, err %v", subjects(page), err)
	}
	if len(page.Errors) != 1 || page.Errors[0].Account != "home" || !errors.Is(page.Errors[0].Err, email.ErrUnreachable) || page.AllFailed() {
		t.Fatalf("errors = %+v", page.Errors)
	}
	w.boxes["work"].err = email.ErrAuthFailed
	page, _ = email.NewInbox(w.deps()).List(context.Background(), email.InboxQuery{})
	if !page.AllFailed() || len(page.Messages) != 0 {
		t.Fatalf("all failed: %+v", page)
	}
}

func TestListAccountErrors(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {}, "home": {}})
	w.invalid = []string{"broken"}
	in := email.NewInbox(w.deps())
	for _, name := range []string{"travel", "broken"} {
		_, err := in.List(context.Background(), email.InboxQuery{Account: name})
		if !errors.Is(err, email.ErrUnknownAccount) || !strings.Contains(err.Error(), "home, work") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, limit := range []int{-1, email.MaxLimit + 1} {
		if _, err := in.List(context.Background(), email.InboxQuery{Limit: limit}); !errors.Is(err, email.ErrInvalidQuery) {
			t.Errorf("limit %d: err = %v", limit, err)
		}
	}
	if _, err := in.Search(context.Background(), "", email.SearchQuery{}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("search without criterion: err = %v", err)
	}
}

func TestNoAccount(t *testing.T) {
	cases := map[string]*world{
		"none":     newWorld(nil),
		"invalid":  {invalid: []string{"broken"}},
		"disabled": {boxes: map[string]*fakeBox{"work": {}}, disabled: true},
	}
	for name, w := range cases {
		in := email.NewInbox(w.deps())
		if _, err := in.List(context.Background(), email.InboxQuery{}); !errors.Is(err, email.ErrNoAccount) {
			t.Errorf("%s: list err = %v", name, err)
		}
		if _, err := in.Get(context.Background(), "work:x"); !errors.Is(err, email.ErrNoAccount) {
			t.Errorf("%s: get err = %v", name, err)
		}
	}
	if _, err := email.NewInbox(email.Deps{}).List(context.Background(), email.InboxQuery{}); !errors.Is(err, email.ErrNoAccount) {
		t.Errorf("no settings: err = %v", err)
	}
}

func TestSettingsAreReadOnEachCall(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {summaries: []email.Summary{summary("w1", 1)}}})
	in := email.NewInbox(w.deps())
	if _, err := in.List(context.Background(), email.InboxQuery{}); err != nil {
		t.Fatal(err)
	}
	w.boxes["home"] = &fakeBox{summaries: []email.Summary{summary("h1", 0)}}
	page, err := in.List(context.Background(), email.InboxQuery{})
	if err != nil || subjects(page) != "home/h1,work/w1" {
		t.Fatalf("page = %s, err %v", subjects(page), err)
	}
}

func TestSearchPassesTheCriteria(t *testing.T) {
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{summary("w1", 1)}},
		"home": {},
	})
	q := email.SearchQuery{Text: "invoice", From: "bob", UnseenOnly: true, Since: t0, Query: email.Query{Mailbox: "Archive", Limit: 5}}
	page, err := email.NewInbox(w.deps()).Search(context.Background(), "", q)
	if err != nil || subjects(page) != "work/w1" {
		t.Fatalf("page = %s, err %v", subjects(page), err)
	}
	for id, b := range w.boxes {
		if got := b.searches; len(got) != 1 || got[0] != q {
			t.Errorf("%s searches = %+v, want %+v", id, got, q)
		}
	}
}

func TestGetByReference(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {messages: map[email.MessageID]email.Message{"v1.1:2": {Subject: "hi"}}}})
	in := email.NewInbox(w.deps())
	msg, err := in.Get(context.Background(), "work:v1.1:2")
	if err != nil || msg.Subject != "hi" {
		t.Fatalf("msg = %+v, err %v", msg, err)
	}
	// The reference of an attachment of the index opens its mail (E24-6).
	if msg, err := in.Get(context.Background(), "work:v1.1:2#1"); err != nil || msg.Subject != "hi" {
		t.Fatalf("the mail of an attachment = %+v, err %v", msg, err)
	}
	// Only the read opens it: a reply to an attachment's reference is refused.
	if _, _, err := in.Headers(context.Background(), "work:v1.1:2#1"); !errors.Is(err, email.ErrInvalidMessageID) {
		t.Errorf("the headers of an attachment's reference: %v", err)
	}
	if _, err := in.Get(context.Background(), "home:x"); !errors.Is(err, email.ErrUnknownAccount) {
		t.Errorf("unknown account: err = %v", err)
	}
	for _, ref := range []string{"", "work", ":x", "work:"} {
		if _, err := in.Get(context.Background(), ref); !errors.Is(err, email.ErrInvalidRef) {
			t.Errorf("%q: err = %v", ref, err)
		}
	}
	if _, err := in.Get(context.Background(), "work:missing"); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("missing: err = %v", err)
	}
	noOpener := email.NewInbox(email.Deps{Settings: w.settings})
	if _, err := noOpener.Get(context.Background(), "work:x"); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("no opener: err = %v", err)
	}
}

func TestRef(t *testing.T) {
	ref := email.Ref("work", "", "v1.7:9.SU5CT1g")
	account, stamp, id, err := email.ParseRef(ref)
	if err != nil || account != "work" || stamp != "" || id != "v1.7:9.SU5CT1g" {
		t.Fatalf("ParseRef(%q) = %q, %q, %q, %v", ref, account, stamp, id, err)
	}
	if ref != "work:v1.7:9.SU5CT1g" {
		t.Errorf("ref = %q", ref)
	}
	// The stamp is cut from the part before the first ":", never from the
	// message id, which holds dots of its own.
	ref = email.Ref("work", "0123456789abcdef", "v1.1.1.SU5CT1g")
	account, stamp, id, err = email.ParseRef(ref)
	if err != nil || account != "work" || stamp != "0123456789abcdef" || id != "v1.1.1.SU5CT1g" {
		t.Fatalf("ParseRef(%q) = %q, %q, %q, %v", ref, account, stamp, id, err)
	}
	if ref != "work.0123456789abcdef:v1.1.1.SU5CT1g" {
		t.Errorf("ref = %q", ref)
	}
	for _, bad := range []string{"work.:x", ".abc:x"} {
		if _, _, _, err := email.ParseRef(bad); !errors.Is(err, email.ErrInvalidRef) {
			t.Errorf("ParseRef(%q) = %v", bad, err)
		}
	}
}

// TestStampedReferences: a stamped account lists its messages under
// "<account>.<stamp>:<id>"; a reference whose stamp is not the account's,
// on either side, is an unknown account (ADR 0019).
func TestStampedReferences(t *testing.T) {
	box := &fakeBox{
		summaries: []email.Summary{summary("v1.1.1.SU5CT1g", 1)},
		messages:  map[email.MessageID]email.Message{"v1.1.1.SU5CT1g": {Subject: "hi"}},
	}
	w := newWorld(map[string]*fakeBox{"work": box})
	stamp := "0123456789abcdef"
	stamped := func() ports.Settings {
		s := w.settings()
		acc := s.Modules[email.ID].Accounts["work"]
		acc.Stamp = stamp
		s.Modules[email.ID].Accounts["work"] = acc
		return s
	}
	d := w.deps()
	d.Settings = stamped
	in := email.NewInbox(d)
	page, err := in.List(context.Background(), email.InboxQuery{})
	if err != nil || len(page.Messages) != 1 {
		t.Fatalf("page = %+v, err %v", page, err)
	}
	ref := page.Messages[0].Ref()
	if ref != "work."+stamp+":v1.1.1.SU5CT1g" {
		t.Fatalf("ref = %q", ref)
	}
	if msg, err := in.Get(context.Background(), ref); err != nil || msg.Subject != "hi" {
		t.Fatalf("msg = %+v, err %v", msg, err)
	}
	for _, other := range []string{"work.fedcba9876543210:v1.1.1.SU5CT1g", "work:v1.1.1.SU5CT1g"} {
		if _, err := in.Get(context.Background(), other); !errors.Is(err, email.ErrUnknownAccount) {
			t.Errorf("%q: err = %v, want an unknown account", other, err)
		}
	}
	// An account written by hand has no stamp: a stamped ref is not its own.
	if _, err := email.NewInbox(w.deps()).Get(context.Background(), ref); !errors.Is(err, email.ErrUnknownAccount) {
		t.Errorf("stamped ref on an unstamped account: err = %v", err)
	}
}
