package ports_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestKnowledgeFilterMatches(t *testing.T) {
	march := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	email := ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: "msg-1"}
	meta := ports.KnowledgeMeta{Account: "work", Folders: []string{"INBOX", "Work"}, Sender: "boss@corp.example", SenderDomain: "corp.example", Date: march}
	cases := []struct {
		name   string
		filter ports.KnowledgeFilter
		ref    ports.KnowledgeRef
		meta   ports.KnowledgeMeta
		want   bool
	}{
		{name: "no clause matches nothing", filter: ports.KnowledgeFilter{}, ref: email, meta: meta},
		{name: "kind", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email"}}}, ref: email, meta: meta, want: true},
		{name: "other kind", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "file"}}}, ref: email, meta: meta},
		{name: "refs", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Refs: []string{"msg-2"}}}}, ref: email, meta: meta},
		{name: "except refs", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", ExceptRefs: []string{"msg-1"}}}}, ref: email, meta: meta},
		{name: "except other refs", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", ExceptRefs: []string{"msg-2"}}}}, ref: email, meta: meta, want: true},
		{name: "account", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldAccount, Values: []string{"work"}},
		}}}}, ref: email, meta: meta, want: true},
		{name: "folder not", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldFolder, Values: []string{"INBOX"}, Not: true},
		}}}}, ref: email, meta: meta},
		{name: "one folder of several", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldFolder, Values: []string{"Work"}},
		}}}}, ref: email, meta: meta, want: true},
		{name: "one folder of several excluded", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldFolder, Values: []string{"Work"}, Not: true},
		}}}}, ref: email, meta: meta},
		{name: "no folder, excluded folders", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldFolder, Values: []string{"Spam"}, Not: true},
		}}}}, ref: email, meta: ports.KnowledgeMeta{Account: "work"}, want: true},
		{name: "sender domain", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldSenderDomain, Values: []string{"corp.example"}},
		}}}}, ref: email, meta: meta, want: true},
		{name: "sender not, another", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldSender, Values: []string{"friend@mail.example"}, Not: true},
		}}}}, ref: email, meta: meta, want: true},
		{name: "unknown field", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email", Meta: []ports.KnowledgeMatch{
			{Field: "colour", Values: []string{"red"}},
		}}}}, ref: email, meta: meta},
		{name: "in the range", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email"}}, From: march, To: march}, ref: email, meta: meta, want: true},
		{name: "before the range", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email"}}, From: march.AddDate(0, 0, 1)}, ref: email, meta: meta},
		{name: "after the range", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email"}}, To: march.AddDate(0, 0, -1)}, ref: email, meta: meta},
		{name: "no date with a bound", filter: ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: "email"}}, From: march}, ref: email},
	}
	for _, c := range cases {
		if got := c.filter.Matches(c.ref, c.meta); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestKnowledgeKinds(t *testing.T) {
	for _, k := range ports.KnowledgeKinds() {
		if !ports.KnownKnowledgeKind(k) {
			t.Errorf("%s is not known", k)
		}
	}
	if ports.KnownKnowledgeKind("fax") || len(ports.KnowledgeKinds()) != 7 {
		t.Error("the kinds are those of ADR 0064")
	}
}
