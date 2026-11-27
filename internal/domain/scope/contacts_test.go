package scope_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestKeepsContact(t *testing.T) {
	family, work := "people.s:family", "people.s:work"
	src := func(include, exclude []ports.KnowledgeRule) ports.KnowledgeScopeSource {
		return ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "people", Include: include, Exclude: exclude}
	}
	cases := []struct {
		name   string
		src    ports.KnowledgeScopeSource
		groups []string
		want   bool
	}{
		{"no rule keeps every contact", src(nil, nil), nil, true},
		{"an included group", src([]ports.KnowledgeRule{rule("group", family)}, nil), []string{work, family}, true},
		{"not in the included group", src([]ports.KnowledgeRule{rule("group", family)}, nil), []string{work}, false},
		{"in no group, with a group included", src([]ports.KnowledgeRule{rule("group", family)}, nil), nil, false},
		{"an excluded group", src(nil, []ports.KnowledgeRule{rule("group", work)}), []string{work}, false},
		{"exclusion wins", src([]ports.KnowledgeRule{rule("group", family)}, []ports.KnowledgeRule{rule("group", work)}), []string{family, work}, false},
	}
	for _, c := range cases {
		if got := scope.KeepsContact(c.src, c.groups); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestWithContacts(t *testing.T) {
	ana, family, gone := rule("contact", "people.s:ana"), rule("contact_group", "people.s:family"), rule("contact", "people.s:gone")
	resolve := func(r ports.KnowledgeRule) ([]string, bool) {
		switch r {
		case ana:
			return []string{"Ana@Acme.test", "ana@home.test"}, true
		case family:
			return []string{}, true // a group of contacts without address
		}
		return nil, false
	}
	src := emailSource(
		[]ports.KnowledgeRule{rule("folder", "INBOX"), ana, family, gone, gone},
		[]ports.KnowledgeRule{gone, rule("sender", "@news.test")},
	)
	got, missing := scope.WithContacts(src, resolve)
	wantInclude := []ports.KnowledgeRule{
		rule("folder", "INBOX"), rule("sender", "ana@acme.test"), rule("sender", "ana@home.test"),
		family, gone, gone,
	}
	if !slices.Equal(got.Include, wantInclude) || !slices.Equal(got.Exclude, []ports.KnowledgeRule{rule("sender", "@news.test")}) {
		t.Errorf("rewritten %+v", got)
	}
	if !slices.Equal(missing, []ports.KnowledgeRule{gone}) {
		t.Errorf("missing %v", missing)
	}
	// The source given is left as it was.
	if !slices.Contains(src.Include, ana) {
		t.Errorf("the source was changed: %+v", src)
	}
	// What the rewritten source keeps.
	if !scope.KeepsEmail(got, scope.EmailMeta{Folders: []string{"INBOX"}, Sender: "ana@home.test"}) ||
		scope.KeepsEmail(got, scope.EmailMeta{Folders: []string{"INBOX"}, Sender: "bob@example.test"}) {
		t.Error("the resolved addresses are not the included senders")
	}

	other := ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "people"}
	if out, missing := scope.WithContacts(other, resolve); !scope.SameSource(out, other) || missing != nil {
		t.Errorf("another kind: %+v %v", out, missing)
	}
	plain := emailSource([]ports.KnowledgeRule{rule("sender", "a@b.test")}, nil)
	if out, _ := scope.WithContacts(plain, resolve); !scope.SameSource(out, plain) {
		t.Errorf("no contact rule: %+v", out)
	}
}

func TestAContactRuleLeftUnresolvedIncludesNothing(t *testing.T) {
	src := emailSource([]ports.KnowledgeRule{rule("contact", "people.s:ana")}, []ports.KnowledgeRule{rule("contact", "people.s:bob")})
	if scope.KeepsEmail(src, scope.EmailMeta{Sender: "ana@acme.test"}) {
		t.Error("an unresolved include keeps the mail")
	}
	open := emailSource(nil, []ports.KnowledgeRule{rule("contact_group", "people.s:family")})
	if !scope.KeepsEmail(open, scope.EmailMeta{Sender: "bob@example.test"}) {
		t.Error("an unresolved exclude excludes the mail")
	}
	f := scope.Filter(ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{src}}, nil)
	if f.Matches(ports.KnowledgeRef{Kind: "email", Ref: "m"}, ports.KnowledgeMeta{Account: "work", Sender: "ana@acme.test"}) ||
		f.Matches(ports.KnowledgeRef{Kind: "email", Ref: "m"}, ports.KnowledgeMeta{Account: "work"}) {
		t.Errorf("the filter of an unresolved include matches: %+v", f)
	}
}

func TestWithContactsKeepsOnlyAddresses(t *testing.T) {
	ana, shared := rule("contact", "people.s:ana"), rule("contact", "people.s:shared")
	resolve := func(r ports.KnowledgeRule) ([]string, bool) {
		if r == ana {
			return []string{"@gmail.com", " Ana@Acme.test ", "not an address", "ana@", "a b@acme.test"}, true
		}
		return []string{"@gmail.com", "@"}, true // a third-party card holding only domains
	}
	got, missing := scope.WithContacts(emailSource([]ports.KnowledgeRule{ana}, []ports.KnowledgeRule{shared}), resolve)
	if !slices.Equal(got.Include, []ports.KnowledgeRule{rule("sender", "ana@acme.test")}) || len(got.Exclude) != 0 || missing != nil {
		t.Errorf("rewritten %+v, missing %v", got, missing)
	}
	if scope.KeepsEmail(got, scope.EmailMeta{Sender: "bob@gmail.com"}) {
		t.Error("a contact's @domain widens the include to the domain")
	}

	only, _ := scope.WithContacts(emailSource([]ports.KnowledgeRule{shared}, nil), resolve)
	if !slices.Equal(only.Include, []ports.KnowledgeRule{shared}) {
		t.Errorf("an include with no valid address: %+v", only.Include)
	}
	if scope.KeepsEmail(only, scope.EmailMeta{Sender: "bob@gmail.com"}) {
		t.Error("an include with no valid address keeps the mail")
	}
	f := scope.Filter(ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{only}}, nil)
	if len(f.Clauses) != 0 {
		t.Errorf("the filter of an include with no valid address: %+v", f)
	}
}

func TestNoSenderMatchesAnUnresolvedInclude(t *testing.T) {
	// A mail whose From could not be parsed keeps it raw: no sender value
	// stands for "nothing".
	ana := rule("contact", "people.s:ana")
	src, _ := scope.WithContacts(emailSource([]ports.KnowledgeRule{ana}, nil), func(ports.KnowledgeRule) ([]string, bool) { return nil, false })
	for _, sender := range []string{"<unresolved>", "", "people.s:ana", "contact"} {
		if scope.KeepsEmail(src, scope.EmailMeta{Sender: sender}) {
			t.Errorf("the sender %q matches an unresolved include", sender)
		}
		f := scope.Filter(ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{src}}, nil)
		if f.Matches(ports.KnowledgeRef{Kind: "email", Ref: "m"}, ports.KnowledgeMeta{Account: "work", Sender: sender}) {
			t.Errorf("the filter matches the sender %q", sender)
		}
	}
	// Beside a sender it includes, only that sender is kept.
	mixed, _ := scope.WithContacts(emailSource([]ports.KnowledgeRule{rule("sender", "bob@acme.test"), ana}, nil),
		func(ports.KnowledgeRule) ([]string, bool) { return nil, false })
	f := scope.Filter(ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{mixed}}, nil)
	if !scope.KeepsEmail(mixed, scope.EmailMeta{Sender: "bob@acme.test"}) || scope.KeepsEmail(mixed, scope.EmailMeta{Sender: "<unresolved>"}) ||
		!f.Matches(ports.KnowledgeRef{Kind: "email", Ref: "m"}, ports.KnowledgeMeta{Account: "work", Sender: "bob@acme.test"}) ||
		f.Matches(ports.KnowledgeRef{Kind: "email", Ref: "m"}, ports.KnowledgeMeta{Account: "work", Sender: "<unresolved>"}) {
		t.Errorf("an unresolved include beside a sender: %+v", f)
	}
}

func TestFilterOfAContactSource(t *testing.T) {
	family, work := "people.s:family", "people.s:work"
	f := scope.Filter(ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{{
		Kind: ports.KnowledgeContact, Ref: "people",
		Include: []ports.KnowledgeRule{rule("group", family)}, Exclude: []ports.KnowledgeRule{rule("group", work)},
	}}}, nil)
	ref := ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: "people.s:1"}
	for _, c := range []struct {
		meta ports.KnowledgeMeta
		want bool
	}{
		{ports.KnowledgeMeta{Account: "people", Folders: []string{family}}, true},
		{ports.KnowledgeMeta{Account: "people", Folders: []string{family, work}}, false},
		{ports.KnowledgeMeta{Account: "people"}, false},
		{ports.KnowledgeMeta{Account: "other", Folders: []string{family}}, false},
	} {
		if got := f.Matches(ref, c.meta); got != c.want {
			t.Errorf("%+v: %v", c.meta, got)
		}
	}
}

func TestValidateContactRules(t *testing.T) {
	cases := []struct {
		src  ports.KnowledgeScopeSource
		code errcode.Code
	}{
		{ports.KnowledgeScopeSource{Kind: "contact", Ref: "people", Include: []ports.KnowledgeRule{rule("group", "people.s:g")}}, ""},
		{ports.KnowledgeScopeSource{Kind: "contact", Ref: "people", Exclude: []ports.KnowledgeRule{rule("group", "people:g")}}, ""},
		{ports.KnowledgeScopeSource{Kind: "contact", Ref: "people", Include: []ports.KnowledgeRule{rule("group", "other.s:g")}}, errcode.KnowledgeInvalidRuleValue},
		{ports.KnowledgeScopeSource{Kind: "contact", Ref: "people", Include: []ports.KnowledgeRule{rule("folder", "x")}}, errcode.KnowledgeInvalidRule},
		{ports.KnowledgeScopeSource{Kind: "contact"}, errcode.KnowledgeInvalidSourceRef},
		{emailSource([]ports.KnowledgeRule{rule("contact", "people.s:c1"), rule("contact_group", "people:g")}, []ports.KnowledgeRule{rule("contact", "p:c")}), ""},
		{emailSource([]ports.KnowledgeRule{rule("contact", ".s:c1")}, nil), errcode.KnowledgeInvalidRuleValue},
		{emailSource([]ports.KnowledgeRule{rule("contact", "people:c 1")}, nil), errcode.KnowledgeInvalidRuleValue},
		{emailSource(nil, []ports.KnowledgeRule{rule("contact_group", "people")}), errcode.KnowledgeInvalidRuleValue},
	}
	for _, c := range cases {
		err := scope.Validate(ports.KnowledgeSettings{
			Scopes:       []ports.KnowledgeScope{{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{c.src}}},
			DefaultScope: "default",
		})
		got, _ := errcode.As(err)
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%+v refused: %v", c.src, err)
		case c.code != "" && (got == nil || got.Code != c.code):
			t.Errorf("%+v: %v, want %s", c.src, err, c.code)
		}
	}
}
