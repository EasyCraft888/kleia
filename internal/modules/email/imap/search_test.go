package imap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func searchSubjects(t *testing.T, m *Mailbox, q email.SearchQuery) []string {
	t.Helper()
	got, err := m.Search(context.Background(), q)
	if err != nil {
		t.Fatalf("search %+v: %v", q, err)
	}
	out := make([]string, 0, len(got))
	for _, s := range got {
		out = append(out, s.Subject)
	}
	return out
}

func TestSearchCriteria(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("Invoice October", "Mon, 20 Oct 2026 12:00:00 +0000", "the invoice"), true, received)
	fs.append(t, "INBOX", plainMessage("Invoice November", "Thu, 19 Nov 2026 12:00:00 +0000", "the invoice"), false, received)
	fs.append(t, "INBOX", "From: Carol <carol@example.test>\nSubject: Team lunch\nDate: Thu, 19 Nov 2026 13:00:00 +0000\n\nlunch\n", false, received)
	fs.append(t, "INBOX", plainMessage("Réunion budget", "Fri, 20 Nov 2026 12:00:00 +0000", "Prévoir le café"), true, received)
	m, _ := fs.mailbox(t)

	cases := []struct {
		name string
		q    email.SearchQuery
		want string
	}{
		{"text", email.SearchQuery{Text: "invoice"}, "Invoice November,Invoice October"},
		{"dates: since inclusive, before exclusive", email.SearchQuery{Since: day("2026-11-19"), Before: day("2026-11-20")}, "Team lunch,Invoice November"},
		{"from", email.SearchQuery{From: "carol@example.test"}, "Team lunch"},
		{"unread", email.SearchQuery{UnseenOnly: true}, "Team lunch,Invoice November"},
		{"non-ASCII term", email.SearchQuery{Text: "café"}, "Réunion budget"},
		{"limit keeps the highest UIDs", email.SearchQuery{Text: "invoice", Query: email.Query{Limit: 1}}, "Invoice November"},
		{"nothing matches", email.SearchQuery{Text: "nothing like this"}, ""},
	}
	for _, c := range cases {
		if got := strings.Join(searchSubjects(t, m, c.q), ","); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if w := fs.recorded(); len(w) != 0 {
		t.Fatalf("state-changing commands sent: %v", w)
	}
}

func TestSearchRefusesBadQueries(t *testing.T) {
	fs := newServer(t, modeTLS)
	m, s := fs.mailbox(t)
	bad := []email.SearchQuery{
		{},
		{Text: "x", Query: email.Query{Limit: email.MaxLimit + 1}},
	}
	for _, q := range bad {
		if _, err := m.Search(context.Background(), q); !errors.Is(err, email.ErrInvalidQuery) {
			t.Errorf("%+v: err = %v, want ErrInvalidQuery", q, err)
		}
	}
	if s.count() != 0 {
		t.Fatalf("an invalid query read the password %d time(s)", s.count())
	}
	_, err := m.Search(context.Background(), email.SearchQuery{Text: "x", Query: email.Query{Mailbox: "Missing"}})
	if !errors.Is(err, email.ErrInvalidQuery) {
		t.Fatalf("missing mailbox: err = %v, want ErrInvalidQuery", err)
	}
	if want := email.ErrInvalidQuery.Error() + `: mailbox "Missing"`; err.Error() != want {
		t.Errorf("missing mailbox: %q, want the sentinel and the name only, %q", err, want)
	}
}

func TestSearchFoundMessageCanBeRead(t *testing.T) {
	fs := newServer(t, modeTLS)
	for i := 1; i <= 3; i++ {
		fs.append(t, "INBOX", plainMessage(fmt.Sprintf("report %d", i), "", "numbers"), false, received)
	}
	m, _ := fs.mailbox(t)
	got, err := m.Search(context.Background(), email.SearchQuery{Text: "report 2"})
	if err != nil || len(got) != 1 {
		t.Fatalf("search: %+v, %v", got, err)
	}
	msg, err := m.Get(context.Background(), got[0].ID)
	if err != nil || msg.Subject != "report 2" {
		t.Fatalf("get: %+v, %v", msg, err)
	}
}
