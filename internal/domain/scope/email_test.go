package scope_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// emailSource is the email source of the account "work" with rules.
func emailSource(include, exclude []ports.KnowledgeRule) ports.KnowledgeScopeSource {
	return ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "work", Include: include, Exclude: exclude}
}

func rule(dimension, value string) ports.KnowledgeRule {
	return ports.KnowledgeRule{Dimension: dimension, Value: value}
}

type keepsCase struct {
	name string
	src  ports.KnowledgeScopeSource
	mail scope.EmailMeta
	want bool
}

func keepsCases() []keepsCase {
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mail := scope.EmailMeta{Folders: []string{"INBOX"}, Sender: "Bob@Example.test", Date: jan.AddDate(0, 2, 9)}
	with := func(edit func(*scope.EmailMeta)) scope.EmailMeta {
		m := mail
		m.Folders = append([]string(nil), mail.Folders...)
		edit(&m)
		return m
	}
	return []keepsCase{
		{name: "no rule keeps every mail", src: emailSource(nil, nil), mail: mail, want: true},
		{name: "an included folder", src: emailSource([]ports.KnowledgeRule{rule("folder", "INBOX")}, nil), mail: mail, want: true},
		{name: "INBOX in any case, in the rule", src: emailSource([]ports.KnowledgeRule{rule("folder", "inbox")}, nil), mail: mail, want: true},
		{name: "INBOX in any case, in the mail", src: emailSource(nil, []ports.KnowledgeRule{rule("folder", "INBOX")}),
			mail: with(func(m *scope.EmailMeta) { m.Folders = []string{"Inbox"} })},
		{name: "other folders keep their case", src: emailSource([]ports.KnowledgeRule{rule("folder", "archive")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Folders = []string{"Archive"} })},
		{name: "another folder", src: emailSource([]ports.KnowledgeRule{rule("folder", "Archive")}, nil), mail: mail},
		{name: "one of its folders is included", src: emailSource([]ports.KnowledgeRule{rule("folder", "Work")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Folders = []string{"INBOX", "Work"} }), want: true},
		{name: "one of its folders is excluded", src: emailSource(nil, []ports.KnowledgeRule{rule("folder", "Work")}),
			mail: with(func(m *scope.EmailMeta) { m.Folders = []string{"INBOX", "Work"} })},
		{name: "exclusion wins over inclusion, folder", src: emailSource(
			[]ports.KnowledgeRule{rule("folder", "INBOX")}, []ports.KnowledgeRule{rule("folder", "INBOX")}), mail: mail},
		{name: "an included address, any case", src: emailSource([]ports.KnowledgeRule{rule("sender", "bob@example.test")}, nil), mail: mail, want: true},
		{name: "another address", src: emailSource([]ports.KnowledgeRule{rule("sender", "ann@example.test")}, nil), mail: mail},
		{name: "an included domain", src: emailSource([]ports.KnowledgeRule{rule("sender", "@EXAMPLE.test")}, nil), mail: mail, want: true},
		{name: "a domain is not a suffix", src: emailSource([]ports.KnowledgeRule{rule("sender", "@ample.test")}, nil), mail: mail},
		{name: "an address is not a domain", src: emailSource([]ports.KnowledgeRule{rule("sender", "example.test")}, nil), mail: mail},
		{name: "an address or a domain", src: emailSource([]ports.KnowledgeRule{rule("sender", "ann@x.test"), rule("sender", "@example.test")}, nil),
			mail: mail, want: true},
		{name: "an excluded address", src: emailSource(nil, []ports.KnowledgeRule{rule("sender", "bob@example.test")}), mail: mail},
		{name: "an excluded domain", src: emailSource(nil, []ports.KnowledgeRule{rule("sender", "@example.test")}), mail: mail},
		{name: "exclusion wins over inclusion, sender", src: emailSource(
			[]ports.KnowledgeRule{rule("sender", "bob@example.test")}, []ports.KnowledgeRule{rule("sender", "@example.test")}), mail: mail},
		{name: "another excluded domain", src: emailSource(nil, []ports.KnowledgeRule{rule("sender", "@news.example")}), mail: mail, want: true},
		{name: "since, the very start of the day UTC", src: emailSource([]ports.KnowledgeRule{rule("since", "2026-01-01")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Date = jan }), want: true},
		{name: "since, the last second before UTC", src: emailSource([]ports.KnowledgeRule{rule("since", "2026-01-01")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Date = jan.Add(-time.Second) })},
		{name: "since, compared in UTC", src: emailSource([]ports.KnowledgeRule{rule("since", "2026-01-01")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Date = time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("CET", 3600)) })},
		{name: "the earliest since wins", src: emailSource([]ports.KnowledgeRule{rule("since", "2026-06-01"), rule("since", "2026-01-01")}, nil),
			mail: mail, want: true},
		{name: "since, no date", src: emailSource([]ports.KnowledgeRule{rule("since", "2026-01-01")}, nil),
			mail: with(func(m *scope.EmailMeta) { m.Date = time.Time{} })},
		{name: "every include is met", src: emailSource([]ports.KnowledgeRule{rule("folder", "INBOX"), rule("since", "2026-01-01"), rule("sender", "@example.test")}, nil),
			mail: mail, want: true},
		{name: "one include is not met", src: emailSource([]ports.KnowledgeRule{rule("folder", "INBOX"), rule("since", "2026-06-01")}, nil), mail: mail},
	}
}

func TestKeepsEmail(t *testing.T) {
	for _, c := range keepsCases() {
		if got := scope.KeepsEmail(c.src, c.mail); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestKeepsEmailAgreesWithFilter: the rules applied when the mail is
// listed and at search time keep the same mails (ADR 0068 § What is
// indexed).
func TestKeepsEmailAgreesWithFilter(t *testing.T) {
	for _, c := range keepsCases() {
		f := scope.Filter(ports.KnowledgeScope{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{c.src}}, nil)
		ref := ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: "work:1"}
		if got := f.Matches(ref, scope.EmailChunkMeta("work", c.mail)); got != scope.KeepsEmail(c.src, c.mail) {
			t.Errorf("%s: the filter keeps it: %v, KeepsEmail: %v", c.name, got, !got)
		}
	}
}

func TestEmailChunkMeta(t *testing.T) {
	m := scope.EmailChunkMeta("work", scope.EmailMeta{Folders: []string{"INBOX"}, Sender: " Bob@Example.TEST ",
		Date: time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("CET", 3600))})
	if m.Account != "work" || m.Sender != "bob@example.test" || m.SenderDomain != "example.test" ||
		!m.Date.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || m.Date.Location() != time.UTC || len(m.Folders) != 1 {
		t.Errorf("meta %+v", m)
	}
	if m := scope.EmailChunkMeta("work", scope.EmailMeta{Sender: "no-address"}); m.SenderDomain != "" {
		t.Errorf("a sender with no domain: %+v", m)
	}
}

func TestValidateEmailRules(t *testing.T) {
	ok := []ports.KnowledgeRule{
		rule("sender", "ana@example.test"), rule("sender", "@example.test"), rule("sender", "Ana.B+x@Sub.Example.test"),
		rule("sender", "@xn--bcher-kva.example"), rule("sender", "x@y"),
	}
	for _, r := range ok {
		if err := scope.Validate(settings(emailSource([]ports.KnowledgeRule{r}, []ports.KnowledgeRule{r}))); err != nil {
			t.Errorf("%+v refused: %v", r, err)
		}
	}
	bad := []ports.KnowledgeRule{
		rule("sender", "bob@"), rule("sender", "@"), rule("sender", "@not a domain"), rule("sender", "bob"),
		rule("sender", "a@b@c"), rule("sender", "@-x.example"), rule("sender", "@x..example"), rule("sender", "a b@x.example"),
		rule("folder", " "), rule("since", "2026-13-01"),
	}
	for _, r := range bad {
		err := scope.Validate(settings(emailSource([]ports.KnowledgeRule{r}, nil)))
		if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeInvalidRuleValue {
			t.Errorf("%+v: %v, want knowledge.invalid_rule_value", r, err)
		}
	}
}

func TestValidateAccounts(t *testing.T) {
	gone := emailSource(nil, nil)
	gone.Ref = "gone"
	saved := settings(gone)
	renamed := settings(gone)
	renamed.Scopes[0].Name = "Everything"
	if err := scope.ValidateAccounts(saved, renamed, []string{"work"}); err != nil {
		t.Errorf("an unchanged source on a removed account: %v", err)
	}
	changed := gone
	changed.Include = []ports.KnowledgeRule{rule("folder", "INBOX")}
	err := scope.ValidateAccounts(saved, settings(changed), []string{"work"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeUnknownAccount || c.Params["account"] != "gone" {
		t.Errorf("a changed source on a removed account: %v", err)
	}
	if err := scope.ValidateAccounts(saved, settings(gone, emailSource(nil, nil)), []string{"work"}); err != nil {
		t.Errorf("a new source on a declared account: %v", err)
	}
	file := ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: abs("notes")}
	if err := scope.ValidateAccounts(ports.KnowledgeSettings{}, settings(file), nil); err != nil {
		t.Errorf("a file source: %v", err)
	}
}
