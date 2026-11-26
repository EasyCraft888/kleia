package scope_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/ports"
)

func TestFilter(t *testing.T) {
	notes := abs("notes")
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "a.md")}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "private", "b.md")}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: abs("elsewhere/c.md")}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "msg-1"}},
	}
	jan, march := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	s := ports.KnowledgeScope{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{
		{Kind: "file", Ref: notes, Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: filepath.Join(notes, "private")}}},
		{Kind: "file", Ref: notes}, // the same file twice is one reference
		{Kind: "file", Ref: abs("gone")},
		{Kind: "email", Ref: "pro", Include: []ports.KnowledgeRule{
			{Dimension: "folder", Value: "INBOX"}, {Dimension: "folder", Value: "Work"},
			{Dimension: "since", Value: "2026-03-01"}, {Dimension: "since", Value: "2026-01-01"},
		}, Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "news@shop.example"}, {Dimension: "folder", Value: "Spam"}}},
		{Kind: "memory"},
	}}
	want := &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
		{Kind: "file", Refs: []string{filepath.Join(notes, "a.md"), filepath.Join(notes, "private", "b.md")}},
		{Kind: "email", Since: jan, Meta: []ports.KnowledgeMatch{
			{Field: "account", Values: []string{"pro"}},
			{Field: "folder", Values: []string{"INBOX", "Work"}},
			{Field: "folder", Values: []string{"Spam"}, Not: true},
			{Field: "sender", Values: []string{"news@shop.example"}, Not: true},
		}},
		{Kind: "memory"},
	}}
	if got := scope.Filter(s, indexed); !reflect.DeepEqual(got, want) {
		t.Fatalf("filter\n%+v\nwant\n%+v", got, want)
	}
	if got := scope.Filter(ports.KnowledgeScope{}, indexed); len(got.Clauses) != 0 {
		t.Errorf("an empty scope: %+v", got)
	}

	narrowed := scope.Narrow(want, []string{"email", "note"}, jan, march)
	if len(narrowed.Clauses) != 1 || narrowed.Clauses[0].Kind != "email" || !narrowed.From.Equal(jan) || !narrowed.To.Equal(march) {
		t.Errorf("narrowed %+v", narrowed)
	}
	// Narrowing never widens: a later from and an earlier to win.
	again := scope.Narrow(narrowed, nil, jan.AddDate(0, 0, -1), march.AddDate(0, 0, 1))
	if len(again.Clauses) != 1 || !again.From.Equal(jan) || !again.To.Equal(march) {
		t.Errorf("widened %+v", again)
	}
	if none := scope.Narrow(want, []string{"note"}, time.Time{}, time.Time{}); len(none.Clauses) != 0 {
		t.Errorf("a kind the scope does not hold: %+v", none)
	}
}
