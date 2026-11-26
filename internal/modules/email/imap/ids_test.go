package imap

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

func TestListIDs(t *testing.T) {
	fs := newServer(t, modeTLS)
	if err := fs.user.Create("Archive", nil); err != nil {
		t.Fatal(err)
	}
	fs.append(t, "INBOX", plainMessage("Old", "Mon, 15 Jun 2025 12:00:00 +0000", "old"), true, received)
	fs.append(t, "INBOX", plainMessage("Boundary", "Wed, 31 Dec 2025 23:30:00 -0100", "boundary"), true, received)
	fs.append(t, "INBOX", plainMessage("New", "Tue, 10 Mar 2026 09:00:00 +0000", "new"), true, received)
	fs.append(t, "Archive", plainMessage("Archived", "Thu, 12 Mar 2026 09:00:00 +0000", "archived"), true, received)
	m, _ := fs.mailbox(t)
	ctx := context.Background()

	subjects := func(entries []email.Entry) string {
		var out []string
		for _, e := range entries {
			msg, err := m.Get(ctx, e.ID)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, strings.Join(e.Folders, "+")+"/"+msg.Subject)
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	got, err := m.ListIDs(ctx, email.IDQuery{Mailboxes: []string{"inbox", "Missing"}, Since: day("2026-01-01")})
	if err != nil {
		t.Fatal(err)
	}
	if s := subjects(got); s != "inbox/Boundary,inbox/New" {
		t.Errorf("INBOX since 2026: %s", s)
	}
	for _, e := range got {
		if e.From.Email == "" || e.Date.IsZero() {
			t.Errorf("entry %+v", e)
		}
	}
	got, err = m.ListIDs(ctx, email.IDQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if s := subjects(got); s != "Archive/Archived,INBOX/Boundary,INBOX/New,INBOX/Old" {
		t.Errorf("every folder: %s", s)
	}
	if got, err := m.ListIDs(ctx, email.IDQuery{Mailboxes: []string{"Archive"}, Since: day("2027-01-01")}); err != nil || len(got) != 0 {
		t.Errorf("nothing since: %+v, %v", got, err)
	}
}

// With no folder named, the trash and the spam the server marks (RFC 6154),
// and the folders under them, are left out: a mail deleted in a client is
// forgotten. Named, they are listed; the settings offer them all.
func TestListIDsOfEveryFolderLeavesOutTheTrashAndTheSpam(t *testing.T) {
	fs := newServer(t, modeTLSSpecialUse)
	fs.createFolder(t, "Archive", "")
	fs.createFolder(t, "Bin", imap.MailboxAttrTrash)
	fs.createFolder(t, "Bin/Old", "")
	fs.createFolder(t, "Bulk", imap.MailboxAttrJunk)
	fs.createFolder(t, "Binder", "")
	fs.createFolder(t, "Drafts", imap.MailboxAttrDrafts)
	for _, f := range []string{"INBOX", "Archive", "Bin", "Bin/Old", "Bulk", "Binder", "Drafts"} {
		fs.append(t, f, plainMessage(f, "Tue, 10 Mar 2026 09:00:00 +0000", f), true, received)
	}
	m, _ := fs.mailbox(t)
	ctx := context.Background()
	folders := func(q email.IDQuery) string {
		t.Helper()
		got, err := m.ListIDs(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range got {
			out = append(out, e.Folders...)
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	if got := folders(email.IDQuery{}); got != "Archive,Binder,Drafts,INBOX" {
		t.Errorf("every folder: %s", got)
	}
	if got := folders(email.IDQuery{Mailboxes: []string{"Bin", "Bulk", "Bin/Old"}}); got != "Bin,Bin/Old,Bulk" {
		t.Errorf("named: %s", got)
	}
	all, err := m.Folders(ctx)
	slices.Sort(all)
	if err != nil || strings.Join(all, ",") != "Archive,Bin,Bin/Old,Binder,Bulk,Drafts,INBOX" {
		t.Errorf("folders %v, %v", all, err)
	}
}

func TestListIDsFailures(t *testing.T) {
	fs := newServer(t, modeTLS)
	m, s := fs.mailbox(t)
	s.set("wrong")
	if _, err := m.ListIDs(context.Background(), email.IDQuery{}); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("error %v", err)
	}
}

func TestListIDsTransientRefusalFails(t *testing.T) {
	fs := newServer(t, modeTLS)
	m, _ := fs.mailbox(t)
	fs.refuseExamine.Store(true)
	if _, err := m.ListIDs(context.Background(), email.IDQuery{}); !errors.Is(err, email.ErrUnreachable) || strings.Contains(err.Error(), "later") {
		t.Errorf("error %v", err)
	}
}

func TestReadSessionLogsInOnce(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("One", "Tue, 10 Mar 2026 09:00:00 +0000", "one"), true, received)
	fs.append(t, "INBOX", plainMessage("Two", "Tue, 10 Mar 2026 10:00:00 +0000", "two"), true, received)
	m, _ := fs.mailbox(t)
	ctx := context.Background()
	got, err := m.ListIDs(ctx, email.IDQuery{})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	before := fs.logins.Load()
	var subjects []string
	err = m.ReadSession(ctx, func(get func(email.MessageID) (email.Message, error)) error {
		for _, e := range append(got, email.Entry{ID: "v1.1.99.SU5CT1g"}, email.Entry{ID: "bad"}) {
			msg, err := get(e.ID)
			if err != nil {
				subjects = append(subjects, "error")
				continue
			}
			subjects = append(subjects, msg.Subject)
		}
		return nil
	})
	if err != nil || fs.logins.Load()-before != 1 || strings.Join(subjects, ",") != "One,Two,error,error" {
		t.Errorf("%v, %d logins, %v", err, fs.logins.Load()-before, subjects)
	}
}

func TestFolders(t *testing.T) {
	fs := newServer(t, modeTLS)
	if err := fs.user.Create("Archive", nil); err != nil {
		t.Fatal(err)
	}
	m, s := fs.mailbox(t)
	got, err := m.Folders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"Archive", "INBOX"}) {
		t.Errorf("folders %v", got)
	}
	s.set("wrong")
	if _, err := m.Folders(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("error %v", err)
	}
}
