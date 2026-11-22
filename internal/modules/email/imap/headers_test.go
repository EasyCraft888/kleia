package imap

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

const threadedMessage = "From: Bob <bob@example.test>\nTo: Alice <alice@example.test>\nSubject: Lunch on Friday\n" +
	"Date: Fri, 20 Nov 2026 10:00:00 +0100\nMessage-ID: <lunch-3@example.test>\n" +
	"In-Reply-To: <lunch-2@example.test>\nReferences: <lunch-1@example.test>\n <lunch-2@example.test>\n" +
	"MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n\nSecret body.\n"

// TestHeadersReadsTheThreading: the sender, subject, date and the ids of
// the message, brackets included, from EXAMINE and BODY.PEEK: the message
// stays unread and its body is never fetched.
func TestHeadersReadsTheThreading(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", threadedMessage, false, received)
	m, _ := fs.mailbox(t)
	ctx := context.Background()
	list, err := m.List(ctx, email.Query{})
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v, %v", list, err)
	}
	h, err := m.Headers(ctx, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	want := email.Headers{
		From: email.Address{Name: "Bob", Email: "bob@example.test"}, Subject: "Lunch on Friday",
		MessageID: "<lunch-3@example.test>", InReplyTo: []string{"<lunch-2@example.test>"},
		References: []string{"<lunch-1@example.test>", "<lunch-2@example.test>"},
	}
	if h.From != want.From || h.Subject != want.Subject || h.MessageID != want.MessageID ||
		!slices.Equal(h.InReplyTo, want.InReplyTo) || !slices.Equal(h.References, want.References) {
		t.Errorf("headers = %+v, want %+v", h, want)
	}
	if !h.Date.Equal(time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("date = %v", h.Date)
	}
	if w := fs.recorded(); len(w) != 0 {
		t.Errorf("state-changing commands: %v", w)
	}
	if cmds := commands(fs.wire.String()); count(cmds, "EXAMINE") != 2 || count(cmds, "SELECT") != 0 {
		t.Errorf("commands %v", cmds)
	}
	unseen, err := m.List(ctx, email.Query{})
	if err != nil || unseen[0].Seen {
		t.Errorf("the message was marked read: %v, %v", unseen, err)
	}
}

// TestHeadersWithoutIDs: a message without id headers has none; the caller
// refuses to reply to it.
func TestHeadersWithoutIDs(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("no ids", "", "hi"), false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := m.Headers(context.Background(), list[0].ID)
	if err != nil || h.MessageID != "" || h.InReplyTo != nil || h.References != nil || h.Subject != "no ids" {
		t.Errorf("headers %+v, %v", h, err)
	}
}

// TestHeadersRefusesBadIDs: as Get, a malformed id is invalid and connects
// nowhere; a stale mailbox, a missing UID or mailbox is not found.
func TestHeadersRefusesBadIDs(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", threadedMessage, false, received)
	m, s := fs.mailbox(t)
	ctx := context.Background()
	if _, err := m.Headers(ctx, "v1.x"); !errors.Is(err, email.ErrInvalidMessageID) || s.count() != 0 {
		t.Fatalf("malformed: %v, %d password read(s)", err, s.count())
	}
	list, err := m.List(ctx, email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := parseID(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	stale, missing, gone := ref, ref, ref
	stale.uidValidity++
	missing.uid += 10
	gone.mailbox = "Deleted"
	for name, r := range map[string]messageRef{"stale": stale, "missing UID": missing, "missing mailbox": gone} {
		if _, err := m.Headers(ctx, r.id()); !errors.Is(err, email.ErrMessageNotFound) {
			t.Errorf("%s: err = %v, want ErrMessageNotFound", name, err)
		}
	}
}

func TestMsgIDs(t *testing.T) {
	got := msgIDs("<a@x.test> (comment) junk <b@y.test>\r\n <c@z.test> <>")
	if want := []string{"<a@x.test>", "<b@y.test>", "<c@z.test>", "<>"}; !slices.Equal(got, want) {
		t.Errorf("msgIDs = %q, want %q", got, want)
	}
	if got := msgIDs(""); got != nil {
		t.Errorf("empty: %q", got)
	}
}
