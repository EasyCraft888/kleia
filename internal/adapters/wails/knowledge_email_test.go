package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeEmailService is the section over settings declaring the email accounts
// of kinds (id → kind); folders lists the folders of an account.
func knowledgeEmailService(t *testing.T, kinds map[string]string, folders func(context.Context, string) ([]string, error)) (*wails.KnowledgeService, *yamlconfig.Store) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	accounts := map[string]ports.AccountConfig{}
	for id, kind := range kinds {
		accounts[id] = ports.AccountConfig{Kind: kind, Config: json.RawMessage(`{"address":"` + id + `@mail.test"}`)}
	}
	s.Modules = map[string]ports.ModuleConfig{"email": {Enabled: true, Accounts: accounts}}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    store,
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil },
		Progress: func() knowledge.Progress { return knowledge.Progress{} },
		Folders:  folders,
	}), store
}

func knowledgeCode(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestKnowledgeEmailAccounts(t *testing.T) {
	svc, _ := knowledgeEmailService(t, map[string]string{
		"work": "imap_smtp", "perso": "gmail", "office": "outlook", "mac": "apple_mail", "classic": "outlook_classic",
	}, nil)
	got, err := svc.EmailAccounts()
	if err != nil {
		t.Fatal(err)
	}
	const no = "email.indexing_unsupported"
	want := []wails.KnowledgeEmailAccountView{
		{ID: "classic", Kind: "outlook_classic", Reason: no},
		{ID: "mac", Kind: "apple_mail", Reason: no},
		{ID: "office", Kind: "outlook", Indexable: true},
		{ID: "perso", Kind: "gmail", Indexable: true},
		{ID: "work", Kind: "imap_smtp", Indexable: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("accounts %+v", got)
	}
	none, _ := knowledgeEmailService(t, nil, nil)
	if got, err := none.EmailAccounts(); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no account: %#v, %v", got, err)
	}
}

func TestKnowledgeEmailFolders(t *testing.T) {
	svc, _ := knowledgeEmailService(t, map[string]string{"work": "imap_smtp"}, func(_ context.Context, account string) ([]string, error) {
		switch account {
		case "work":
			return []string{"INBOX", "Archive"}, nil
		case "empty":
			return nil, nil
		}
		return nil, errcode.New(errcode.EmailAuthFailed, "account", account)
	})
	if got, err := svc.EmailFolders(context.Background(), "work"); err != nil || !slices.Equal(got, []string{"INBOX", "Archive"}) {
		t.Errorf("folders %v, %v", got, err)
	}
	if got, err := svc.EmailFolders(context.Background(), "empty"); err != nil || got == nil {
		t.Errorf("no folder: %#v, %v", got, err)
	}
	if _, err := svc.EmailFolders(context.Background(), "broken"); knowledgeCode(err) != errcode.EmailAuthFailed {
		t.Errorf("failure %v", err)
	}
	none, _ := knowledgeEmailService(t, nil, nil)
	if _, err := none.EmailFolders(context.Background(), "work"); knowledgeCode(err) != errcode.EmailIndexingUnsupported {
		t.Errorf("no lister: %v", err)
	}
	odd, _ := knowledgeEmailService(t, nil, func(context.Context, string) ([]string, error) { return nil, errors.New("odd") })
	if _, err := odd.EmailFolders(context.Background(), "work"); knowledgeCode(err) != errcode.Internal {
		t.Errorf("uncoded failure: %v", err)
	}
}

func TestKnowledgeEmailSourcesShownAndReplaced(t *testing.T) {
	svc, store := knowledgeEmailService(t, map[string]string{"work": "imap_smtp", "home": "imap_smtp"}, nil)
	inbox := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "INBOX"}}}
	home := ports.KnowledgeScopeSource{Kind: "email", Ref: "home"}
	for _, src := range []ports.KnowledgeScopeSource{inbox, home} {
		if err := svc.AddEmailSource("default", src); err != nil {
			t.Fatal(err)
		}
	}
	view, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeEmailSourceView{
		{Account: "work", Include: []wails.KnowledgeRuleView{{Dimension: "folder", Value: "INBOX"}}, Exclude: []wails.KnowledgeRuleView{}},
		{Account: "home", Include: []wails.KnowledgeRuleView{}, Exclude: []wails.KnowledgeRuleView{}},
	}
	if !reflect.DeepEqual(view.Scopes[0].Emails, want) {
		t.Errorf("emails %+v", view.Scopes[0].Emails)
	}

	// The edit replaces the source in place; an empty list of rules is none.
	next := inbox
	next.Include = []ports.KnowledgeRule{{Dimension: "folder", Value: "Archive"}, {Dimension: "since", Value: "2026-05-26"}}
	next.Exclude = []ports.KnowledgeRule{{Dimension: "sender", Value: "@news.example"}}
	if err := svc.ReplaceEmailSource("default", inbox, next); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 2 || !reflect.DeepEqual(got[0], next) {
		t.Errorf("sources %+v", got)
	}
	// Edited into a source the scope holds already: kept once.
	emptied := home
	emptied.Include, emptied.Exclude = []ports.KnowledgeRule{}, []ports.KnowledgeRule{}
	if err := svc.ReplaceEmailSource("default", emptied, next); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || !reflect.DeepEqual(got[0], next) {
		t.Errorf("sources %+v", got)
	}

	cases := []struct {
		id        string
		old, next ports.KnowledgeScopeSource
		want      errcode.Code
	}{
		{"default", inbox, next, errcode.KnowledgeSourceNotFound},
		{"nope", next, inbox, errcode.KnowledgeScopeNotFound},
		{"default", next, ports.KnowledgeScopeSource{Kind: "email", Ref: "gone"}, errcode.KnowledgeUnknownAccount},
		{"default", next, ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "ana@"}}}, errcode.KnowledgeInvalidRuleValue},
		{"default", next, ports.KnowledgeScopeSource{Kind: "file", Ref: "/notes"}, errcode.KnowledgeInvalidSourceRef},
	}
	for _, c := range cases {
		if got := knowledgeCode(svc.ReplaceEmailSource(c.id, c.old, c.next)); got != c.want {
			t.Errorf("%+v → %+v: %q, want %q", c.old, c.next, got, c.want)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || !reflect.DeepEqual(got[0], next) {
		t.Errorf("a refusal saved: %+v", got)
	}
}

func TestKnowledgeStoreRemote(t *testing.T) {
	svc, store, _ := newKnowledgeService(t, nil, nil)
	view, err := svc.Get(context.Background())
	if err != nil || view.Store.Remote {
		t.Fatalf("local store: %+v, %v", view.Store, err)
	}
	for _, c := range []struct {
		url     string
		trusted bool
		remote  bool
	}{
		{"https://qdrant.example.com:6333", false, true},
		{"https://qdrant.example.com:6333", true, false},
		{"http://localhost:6333", false, false},
	} {
		s := store.Current()
		s.Knowledge.Store = ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: "qdrant"}, URL: c.url, Collection: "kleia", Trusted: c.trusted}
		if err := store.Save(s); err != nil {
			t.Fatal(err)
		}
		view, err := svc.Get(context.Background())
		if err != nil || view.Store.Remote != c.remote {
			t.Errorf("%s trusted=%v: remote %v, %v", c.url, c.trusted, view.Store.Remote, err)
		}
	}
}

func TestKnowledgeRemoveEmailSource(t *testing.T) {
	svc, store := knowledgeEmailService(t, map[string]string{"work": "imap_smtp"}, nil)
	inbox := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "INBOX"}}}
	all := ports.KnowledgeScopeSource{Kind: "email", Ref: "work"}
	for _, src := range []ports.KnowledgeScopeSource{inbox, all} {
		if err := svc.AddEmailSource("default", src); err != nil {
			t.Fatal(err)
		}
	}
	// As the view sends it: empty lists of rules.
	shown := all
	shown.Include, shown.Exclude = []ports.KnowledgeRule{}, []ports.KnowledgeRule{}
	if err := svc.RemoveEmailSource("default", shown); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || !reflect.DeepEqual(got[0], inbox) {
		t.Errorf("sources %+v", got)
	}
	for _, c := range []struct {
		id   string
		src  ports.KnowledgeScopeSource
		want errcode.Code
	}{
		{"default", all, errcode.KnowledgeSourceNotFound},
		{"default", ports.KnowledgeScopeSource{Kind: "file", Ref: "work", Include: inbox.Include}, errcode.KnowledgeSourceNotFound},
		{"nope", inbox, errcode.KnowledgeScopeNotFound},
	} {
		if got := knowledgeCode(svc.RemoveEmailSource(c.id, c.src)); got != c.want {
			t.Errorf("%s %+v: %q, want %q", c.id, c.src, got, c.want)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 {
		t.Errorf("a refusal saved: %+v", got)
	}
}
