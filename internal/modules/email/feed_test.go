package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// listingBox is a mailbox that lists its ids.
type listingBox struct {
	*fakeBox
	entries []email.Entry
	listErr error
	queries []email.IDQuery
}

func (b *listingBox) ListIDs(_ context.Context, q email.IDQuery) ([]email.Entry, error) {
	b.queries = append(b.queries, q)
	if b.listErr != nil {
		return nil, b.listErr
	}
	var out []email.Entry
	for _, e := range b.entries {
		if len(q.Mailboxes) == 0 || slices.ContainsFunc(e.Folders, func(f string) bool { return slices.Contains(q.Mailboxes, f) }) {
			out = append(out, e)
		}
	}
	return out, nil
}

// feedWorld is the world of inbox_test.go, some of its mailboxes listing
// their ids.
func feedWorld(listers map[string]*listingBox, plain ...string) *email.Feed {
	boxes := map[string]*fakeBox{}
	for id, b := range listers {
		boxes[id] = b.fakeBox
	}
	for _, id := range plain {
		boxes[id] = &fakeBox{}
	}
	w := newWorld(boxes)
	d := w.deps()
	d.Open[email.KindIMAPSMTP] = func(acc email.Account) (email.Mailbox, error) {
		mb, err := w.open(acc)
		if err != nil {
			return nil, err
		}
		for _, b := range listers {
			if b.fakeBox == mb {
				return b, nil
			}
		}
		return mb, nil
	}
	return email.NewFeed(d)
}

func entry(id, folder, from string, date time.Time) email.Entry {
	return email.Entry{ID: email.MessageID(id), Folders: []string{folder}, From: email.Address{Email: from}, Date: date}
}

func TestFeedListsWhatTheSourcesKeep(t *testing.T) {
	march := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	versioned := entry("1", "INBOX", "Bob@Example.test", march)
	versioned.Version = "v1"
	work := &listingBox{fakeBox: &fakeBox{}, entries: []email.Entry{
		versioned,
		entry("2", "Archive", "carol@example.test", march),
		entry("3", "INBOX", "dave@example.test", march.AddDate(-1, 0, 0)),
		entry("4", "INBOX", "letter@news.example", march),
		entry("5", "Spam", "x@spam.example", march),
	}}
	f := feedWorld(map[string]*listingBox{"work": work})
	if f.Kind() != ports.KnowledgeEmail {
		t.Fatal(f.Kind())
	}
	rules := ports.KnowledgeScopeSource{Kind: "email", Ref: "work",
		Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "INBOX"}, {Dimension: "since", Value: "2026-01-01"}},
		Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "@news.example"}}}
	spam := ports.KnowledgeScopeSource{Kind: "email", Ref: "work",
		Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "Spam"}},
		Exclude: []ports.KnowledgeRule{{Dimension: "folder", Value: "Spam"}}}
	got, err := f.List(context.Background(), []ports.KnowledgeScopeSource{rules, spam, rules, {Kind: "email", Ref: "gone"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Ref != "work:1" || got.Items[0].Version != "v1" || len(got.Failures) != 0 {
		t.Fatalf("listing %+v", got)
	}
	meta := got.Items[0].Meta
	if meta.Account != "work" || meta.Sender != "bob@example.test" || meta.SenderDomain != "example.test" ||
		!slices.Equal(meta.Folders, []string{"INBOX"}) || !meta.Date.Equal(march) {
		t.Errorf("meta %+v", meta)
	}
	// The window: INBOX since the earliest date, twice (the same source
	// twice); the source whose folders are all excluded lists nothing.
	want := email.IDQuery{Mailboxes: []string{"INBOX"}, Since: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if len(work.queries) != 2 || !slices.Equal(work.queries[0].Mailboxes, want.Mailboxes) || !work.queries[0].Since.Equal(want.Since) {
		t.Errorf("queries %+v", work.queries)
	}

	// No folder rule: every folder, but those excluded.
	work.queries = nil
	all := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Exclude: []ports.KnowledgeRule{{Dimension: "folder", Value: "Spam"}}}
	got, err = f.List(context.Background(), []ports.KnowledgeScopeSource{all}, nil)
	if err != nil || len(got.Items) != 4 || len(work.queries[0].Mailboxes) != 0 {
		t.Errorf("listing %+v, %v, queries %+v", got, err, work.queries)
	}
}

func TestFeedFailuresHoldTheIndexedMail(t *testing.T) {
	broken := &listingBox{fakeBox: &fakeBox{}, listErr: email.ErrAuthFailed}
	odd := &listingBox{fakeBox: &fakeBox{}, listErr: errors.New("odd")}
	f := feedWorld(map[string]*listingBox{"home": broken, "odd": odd}, "gmail")
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "home:1"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "work:2"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "not a ref"}},
	}
	srcs := []ports.KnowledgeScopeSource{{Kind: "email", Ref: "home"}, {Kind: "email", Ref: "gmail"}, {Kind: "email", Ref: "odd"}, {Kind: "email", Ref: "nobox"}}
	got, err := f.List(context.Background(), srcs, indexed)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]errcode.Code{}
	for _, fl := range got.Failures {
		c, ok := errcode.As(fl.Err)
		if !ok {
			t.Fatalf("uncoded failure %v", fl.Err)
		}
		codes[fl.Account] = c.Code
	}
	want := map[string]errcode.Code{"home": errcode.EmailAuthFailed, "gmail": errcode.EmailIndexingUnsupported, "odd": errcode.Internal}
	for k, v := range want {
		if codes[k] != v {
			t.Errorf("failures %v, want %v", codes, want)
		}
	}
	if !slices.Equal(got.Held, []string{"home:1"}) || len(got.Items) != 0 {
		t.Errorf("listing %+v", got)
	}
}

func TestFeedHoldsTheMailOfAnAccountItCannotUse(t *testing.T) {
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "work:1"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "broken:2"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "gone:3"}},
	}
	srcs := []ports.KnowledgeScopeSource{{Kind: "email", Ref: "work"}, {Kind: "email", Ref: "broken"}, {Kind: "email", Ref: "gone"}}
	w := newWorld(map[string]*fakeBox{"work": {}})
	w.invalid = []string{"broken"} // a configuration that does not decode
	w.disabled = true              // the module disabled
	got, err := email.NewFeed(w.deps()).List(context.Background(), srcs, indexed)
	if err != nil || len(got.Items)+len(got.Failures) != 0 || !slices.Equal(got.Held, []string{"broken:2", "work:1"}) {
		t.Errorf("listing %+v, %v", got, err)
	}
	if len(w.opened) != 0 {
		t.Errorf("opened %+v", w.opened)
	}
}

// kindWorld is the world of inbox_test.go plus an account of kind.
func kindWorld(kind string) (*world, email.Deps) {
	w := newWorld(map[string]*fakeBox{"work": {}})
	d := w.deps()
	d.Settings = func() ports.Settings {
		s := w.settings()
		s.Modules[email.ID].Accounts["perso"] = ports.AccountConfig{Kind: kind, Config: json.RawMessage(`{"appAccount":"mail-account-1","address":"perso@icloud.test"}`)}
		return s
	}
	d.Open[kind] = func(email.Account) (email.Mailbox, error) { return nil, errors.New("opened") }
	d.Available = map[string]func() bool{kind: func() bool { return false }}
	return w, d
}

func TestFeedTellsAnUnindexableKindWithoutOpeningIt(t *testing.T) {
	_, d := kindWorld(email.KindAppleMail)
	f := email.NewFeed(d)
	got, err := f.List(context.Background(), []ports.KnowledgeScopeSource{{Kind: "email", Ref: "perso"}}, nil)
	if err != nil || len(got.Failures) != 1 {
		t.Fatalf("listing %+v, %v", got, err)
	}
	if c, ok := errcode.As(got.Failures[0].Err); !ok || c.Code != errcode.EmailIndexingUnsupported || c.Params["account"] != "perso" {
		t.Errorf("failure %v", got.Failures[0].Err)
	}
	failures, err := f.Read(context.Background(), []string{"perso:1"}, func(string, []ports.KnowledgeSection) error { return nil })
	if err != nil || len(failures) != 1 {
		t.Errorf("read %+v, %v", failures, err)
	}
}

func TestFeedListStoppedByItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	box := &listingBox{fakeBox: &fakeBox{}, listErr: context.Canceled}
	if _, err := feedWorld(map[string]*listingBox{"work": box}).List(ctx, []ports.KnowledgeScopeSource{{Kind: "email", Ref: "work"}}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

// sessionBox reads over sessions, and counts them.
type sessionBox struct {
	*listingBox
	sessions int
	getErr   map[email.MessageID]error
}

func (b *sessionBox) ReadSession(_ context.Context, read func(get func(email.MessageID) (email.Message, error)) error) error {
	b.sessions++
	return read(func(id email.MessageID) (email.Message, error) {
		if err := b.getErr[id]; err != nil {
			return email.Message{}, err
		}
		return b.Get(context.Background(), id)
	})
}

func readAll(t *testing.T, f *email.Feed, refs ...string) (map[string]string, []ports.KnowledgeFeedFailure, error) {
	t.Helper()
	got := map[string]string{}
	failures, err := f.Read(context.Background(), refs, func(ref string, sections []ports.KnowledgeSection) error {
		// One section, without metadata: its chunks carry the listing's.
		if len(sections) != 1 || !reflect.ValueOf(sections[0].Meta).IsZero() {
			t.Fatalf("%s: sections %+v", ref, sections)
		}
		got[ref] = sections[0].Text
		return nil
	})
	return got, failures, err
}

func TestFeedReadsTheIndexTextOverOneSession(t *testing.T) {
	box := &sessionBox{listingBox: &listingBox{fakeBox: &fakeBox{messages: map[email.MessageID]email.Message{
		"1": {Subject: "Budget", Text: "The pelican.\n-- \nAlice"},
		"3": {Subject: "Lunch", Text: "The otter."},
		"5": {Subject: "Last", Text: "The badger."},
	}}}, getErr: map[email.MessageID]error{"4": errors.New("unreadable")}}
	w := newWorld(map[string]*fakeBox{"work": box.fakeBox})
	d := w.deps()
	d.Open[email.KindIMAPSMTP] = func(email.Account) (email.Mailbox, error) { return box, nil }
	f := email.NewFeed(d)
	// 2 is gone since the listing, 4 cannot be read: both skipped.
	got, failures, err := readAll(t, f, "work:1", "work:2", "work:3", "work:4", "work:5", "work.old:6", "nobody:7", "bad ref")
	if err != nil || len(failures) != 0 || box.sessions != 1 {
		t.Fatalf("%v, %+v, %d sessions", err, failures, box.sessions)
	}
	if len(got) != 3 || got["work:1"] != "Subject: Budget\n\nThe pelican." || got["work:5"] == "" {
		t.Errorf("texts %q", got)
	}

	// The connection lost: the account fails, its other mail left.
	box.getErr["3"] = email.ErrUnreachable
	got, failures, err = readAll(t, f, "work:1", "work:3", "work:5")
	if err != nil || len(got) != 1 || len(failures) != 1 {
		t.Fatalf("%v, %q, %+v", err, got, failures)
	}
	if c, ok := errcode.As(failures[0].Err); !ok || c.Code != errcode.EmailUnreachable {
		t.Errorf("failure %v", failures[0].Err)
	}

	// The indexer's own failure stops the read.
	stop := errors.New("store down")
	if _, err := f.Read(context.Background(), []string{"work:1", "work:5"}, func(string, []ports.KnowledgeSection) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("error %v", err)
	}
}

func TestFeedReadsWithoutASession(t *testing.T) {
	box := &listingBox{fakeBox: &fakeBox{messages: map[email.MessageID]email.Message{"1": {Subject: "Budget"}}}}
	f := feedWorld(map[string]*listingBox{"work": box})
	got, failures, err := readAll(t, f, "work:1", "work:2")
	if err != nil || len(failures) != 0 || got["work:1"] != "Subject: Budget" || len(got) != 1 {
		t.Errorf("%v, %+v, %q", err, failures, got)
	}
	box.err = email.ErrAuthFailed
	if _, failures, _ := readAll(t, f, "work:1"); len(failures) != 1 {
		t.Errorf("failures %+v", failures)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	box.err = context.Canceled
	if _, err := f.Read(ctx, []string{"work:1"}, func(string, []ports.KnowledgeSection) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled read: %v", err)
	}
}

// folderBox is a mailbox that lists its folders.
type folderBox struct {
	*fakeBox
	folders []string
}

func (b *folderBox) Folders(context.Context) ([]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.folders, nil
}

func TestFeedFolders(t *testing.T) {
	work := &folderBox{fakeBox: &fakeBox{}, folders: []string{"INBOX", "Archive"}}
	broken := &folderBox{fakeBox: &fakeBox{err: email.ErrAuthFailed}}
	w := newWorld(map[string]*fakeBox{"work": work.fakeBox, "broken": broken.fakeBox, "plain": {}})
	d := w.deps()
	d.Open[email.KindIMAPSMTP] = func(acc email.Account) (email.Mailbox, error) {
		mb, err := w.open(acc)
		for _, b := range []*folderBox{work, broken} {
			if b.fakeBox == mb {
				return b, nil
			}
		}
		return mb, err
	}
	d.Settings = func() ports.Settings {
		s := w.settings()
		s.Modules[email.ID].Accounts["perso"] = ports.AccountConfig{Kind: email.KindAppleMail, Config: []byte(`{"appAccount":"mail-account-1","address":"me@icloud.example"}`)}
		return s
	}
	f := email.NewFeed(d)
	got, err := f.Folders(context.Background(), "work")
	if err != nil || !slices.Equal(got, []string{"INBOX", "Archive"}) {
		t.Fatalf("folders %v, %v", got, err)
	}
	want := map[string]errcode.Code{
		"broken": errcode.EmailAuthFailed, "plain": errcode.EmailIndexingUnsupported,
		"perso": errcode.EmailIndexingUnsupported, "nobody": errcode.EmailUnknownAccount,
	}
	for account, code := range want {
		_, err := f.Folders(context.Background(), account)
		if c, ok := errcode.As(err); !ok || c.Code != code {
			t.Errorf("%s: %v, want %s", account, err, code)
		}
	}
	if len(w.opened) != 3 {
		t.Errorf("opened %d mailboxes, want 3: the mail-app account is refused before", len(w.opened))
	}
}
