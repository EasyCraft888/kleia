package contacts_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
)

func feedSources(srcs ...ports.KnowledgeScopeSource) []ports.KnowledgeScopeSource { return srcs }

func TestFeedListsTheContactsTheSourcesKeep(t *testing.T) {
	f := contacts.NewFeed(deps(map[string]*memBook{"work": work()}))
	if f.Kind() != ports.KnowledgeContact {
		t.Fatalf("kind %s", f.Kind())
	}
	family := contacts.GroupRef("work", stamp, "g1")
	got, err := f.List(context.Background(), feedSources(
		ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "work", Include: []ports.KnowledgeRule{{Dimension: ports.RuleGroup, Value: family}}},
		ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "work", Include: []ports.KnowledgeRule{{Dimension: ports.RuleGroup, Value: family}}},
	), nil)
	if err != nil || len(got.Items) != 1 || len(got.Failures) != 0 {
		t.Fatalf("listing %+v, %v", got, err)
	}
	it := got.Items[0]
	if it.Ref != contacts.Ref("work", stamp, "c1") || it.Meta.Account != "work" || !slices.Equal(it.Meta.Folders, []string{family}) || it.Fingerprint == "" {
		t.Errorf("item %+v", it)
	}

	var texts []string
	failures, err := f.Read(context.Background(), []string{it.Ref, "work.x:unknown"}, func(ref string, s []ports.KnowledgeSection) error {
		texts = append(texts, ref+"\n"+s[0].Text)
		return nil
	})
	if err != nil || failures != nil || len(texts) != 1 || !strings.Contains(texts[0], "Name: Zoé Martin") || !strings.Contains(texts[0], "Zoe@Example.test") {
		t.Errorf("read %q, %v, %v", texts, failures, err)
	}
	stop := errors.New("stop")
	if _, err := f.Read(context.Background(), []string{it.Ref}, func(string, []ports.KnowledgeSection) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("a failing callback: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Read(ctx, []string{it.Ref}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled read: %v", err)
	}
}

func TestFeedHoldsForgetsAndFails(t *testing.T) {
	broken := &memBook{err: contacts.ErrUnreachable}
	d := deps(map[string]*memBook{"work": work(), "down": broken})
	// "off" is declared, but its configuration does not decode: held.
	settings := d.Settings()
	settings.Modules[contacts.ID].Accounts["off"] = ports.AccountConfig{Kind: "nope", Config: json.RawMessage(`{}`)}
	d.Settings = func() ports.Settings { return settings }
	f := contacts.NewFeed(d)
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: "down.s:1"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: "off:1"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: "gone:1"}},
	}
	src := func(ref string) ports.KnowledgeScopeSource {
		return ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: ref}
	}
	got, err := f.List(context.Background(), feedSources(src("work"), src("down"), src("off"), src("gone")), indexed)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || !slices.Equal(got.Held, []string{"down.s:1", "off:1"}) {
		t.Errorf("items %d, held %v", len(got.Items), got.Held)
	}
	if len(got.Failures) != 1 || got.Failures[0].Account != "down" || codeOf(got.Failures[0].Err) != string(errcode.ContactsUnreachable) {
		t.Errorf("failures %+v", got.Failures)
	}
}

func TestFeedReportsATruncatedAccount(t *testing.T) {
	book := work()
	book.capped = true // the account holds more than MaxRead contacts
	f := contacts.NewFeed(deps(map[string]*memBook{"work": book}))
	read, unread := contacts.Ref("work", stamp, "c1"), contacts.Ref("work", stamp, "old")
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: read}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: unread}},
	}
	sources := feedSources(ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "work"})
	got, err := f.List(context.Background(), sources, indexed)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Failures) != 1 || got.Failures[0].Account != "work" || codeOf(got.Failures[0].Err) != string(errcode.ContactsTruncated) {
		t.Errorf("failures %+v", got.Failures)
	}
	// What the source did not hand this pass stays indexed.
	if !slices.Equal(got.Held, []string{unread}) {
		t.Errorf("held %v", got.Held)
	}
	// The listing is in a stable order, whatever the order read.
	slices.Reverse(book.people)
	again, _ := f.List(context.Background(), sources, indexed)
	refs := func(l ports.KnowledgeListing) []string {
		out := make([]string, 0, len(l.Items))
		for _, it := range l.Items {
			out = append(out, it.Ref)
		}
		return out
	}
	if len(got.Items) != 2 || !slices.Equal(refs(got), refs(again)) {
		t.Errorf("orders %v and %v", refs(got), refs(again))
	}
}

func TestFeedFingerprintFollowsTheIndexedText(t *testing.T) {
	book := work()
	f := contacts.NewFeed(deps(map[string]*memBook{"work": book}))
	sources := feedSources(ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "work"})
	first, _ := f.List(context.Background(), sources, nil)
	book.people[1].Version = "v2" // only the etag changed
	second, _ := f.List(context.Background(), sources, nil)
	book.people[1].Notes = "new notes"
	third, _ := f.List(context.Background(), sources, nil)
	fp := func(l ports.KnowledgeListing, ref string) string {
		i := slices.IndexFunc(l.Items, func(it ports.KnowledgeItem) bool { return it.Ref == ref })
		return l.Items[i].Fingerprint
	}
	ref := contacts.Ref("work", stamp, "c2")
	if fp(first, ref) != fp(second, ref) || fp(second, ref) == fp(third, ref) {
		t.Errorf("fingerprints %s %s %s", fp(first, ref), fp(second, ref), fp(third, ref))
	}
}

func TestIndexText(t *testing.T) {
	c := contacts.Contact{
		DisplayName: "Ana", GivenName: "Ana", FamilyName: "Lima", Nickname: "Nana", Organization: "Acme", JobTitle: "CFO",
		Emails:    []contacts.Email{{Address: "ana@acme.test", Label: contacts.LabelWork}},
		Phones:    []contacts.Phone{{Number: "06", Label: contacts.LabelMobile}},
		Addresses: []contacts.Address{{Street: "1 rue", City: "Lyon", Country: "France", Label: contacts.LabelHome}},
		Notes:     "met in Lyon", Birthday: "1990-01-01", URLs: []string{"https://ana.test"},
	}
	want := "Name: Ana\nFull name: Ana Lima\nNickname: Nana\nOrganization: Acme\nJob title: CFO\n" +
		"Email (work): ana@acme.test\nPhone (mobile): 06\nAddress (home): 1 rue, Lyon, France\nNotes: met in Lyon"
	if got := contacts.IndexText(c); got != want {
		t.Errorf("index text %q", got)
	}
}
