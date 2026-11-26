package imap

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Attachments lists the attachments of a multipart message with their rank
// and their decoded size, an inline part left out; ReadAttachment fetches
// one part, decoded, and leaves the message unread.
func TestAttachmentsOfAMultipartMessage(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", multipartMessage(), false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	id := list[0].ID
	parts, err := m.Attachments(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 ||
		parts[0] != (email.AttachmentPart{Index: 1, Attachment: email.Attachment{Name: "a.txt", ContentType: "text/plain", Size: 10}}) ||
		parts[1] != (email.AttachmentPart{Index: 2, Attachment: email.Attachment{Name: "photo.png", ContentType: "image/png", Size: 9}}) {
		t.Fatalf("attachments %+v", parts)
	}
	text, err := m.ReadAttachment(context.Background(), id, 1)
	if err != nil || string(text) != "not a body" {
		t.Errorf("a.txt %q %v", text, err)
	}
	png, err := m.ReadAttachment(context.Background(), id, 2)
	if err != nil || string(png) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("photo.png %q %v", png, err)
	}
	if _, err := m.ReadAttachment(context.Background(), id, 3); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("attachment 3: %v", err)
	}
	if w := fs.recorded(); len(w) != 0 {
		t.Fatalf("state-changing commands sent: %v", w)
	}
	again, err := m.List(context.Background(), email.Query{})
	if err != nil || again[0].Seen {
		t.Fatalf("the message was marked read: %+v, %v", again, err)
	}
}

// One session reads the attachments of several messages; an id of another
// mailbox version, or not of this adapter, is refused.
func TestAttachmentSessionAndStaleIDs(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", multipartMessage(), false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	before := fs.logins.Load()
	err = m.AttachmentSession(context.Background(), func(r email.AttachmentReader) error {
		for range 2 {
			if _, err := r.Attachments(context.Background(), list[0].ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || fs.logins.Load() != before+1 {
		t.Fatalf("%v, %d logins", err, fs.logins.Load()-before)
	}
	ref, _ := parseID(list[0].ID)
	ref.uidValidity++
	if _, err := m.Attachments(context.Background(), ref.id()); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("stale: %v", err)
	}
	if _, err := m.ReadAttachment(context.Background(), "nope", 1); !errors.Is(err, email.ErrInvalidMessageID) {
		t.Errorf("invalid: %v", err)
	}
}
