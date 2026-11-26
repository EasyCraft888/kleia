package gmail

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
)

// attachmentsAPI serves a message with a PDF held apart, an inline image
// of its HTML body and a small text file Gmail inlines in the part.
func attachmentsAPI(t *testing.T) *api {
	t.Helper()
	return newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/attachments/att-pdf"):
			writeJSON(w, 200, map[string]any{"size": 9, "data": b64("%PDF-1.7\n")})
		case strings.HasSuffix(r.URL.Path, "/attachments/att-bad"):
			writeJSON(w, 200, map[string]any{"data": "not base64!"})
		case strings.HasSuffix(r.URL.Path, "/gone"):
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": 404}})
		case r.URL.Query().Get("format") == "full":
			writeJSON(w, 200, fullMessage([]map[string]any{
				{"mimeType": "multipart/related", "parts": []map[string]any{
					{"mimeType": "text/html", "body": map[string]any{"data": b64(`<img src="cid:logo">`)}},
					{"mimeType": "image/png", "filename": "logo.png", "headers": []map[string]string{
						{"name": "Content-Disposition", "value": "inline; filename=logo.png"}, {"name": "Content-ID", "value": "<logo>"},
					}, "body": map[string]any{"attachmentId": "att-logo", "size": 4112}},
				}},
				{"mimeType": "application/pdf", "filename": "contract.pdf", "body": map[string]any{"attachmentId": "att-pdf", "size": 9}},
				{"mimeType": "text/plain", "filename": "notes.txt", "body": map[string]any{"data": b64("The heron."), "size": 10}},
				{"mimeType": "application/pdf", "filename": "damaged.pdf", "body": map[string]any{"attachmentId": "att-bad", "size": 3}},
			}))
		default:
			writeJSON(w, 400, nil)
		}
	})
}

// The attachments of the index are the files of the message but those its
// HTML body shows, ranked in the order of the message.
func TestAttachmentsListsTheFilesNotInline(t *testing.T) {
	a := attachmentsAPI(t)
	mb, _ := New(acc, allowed, a.opts()...)
	got, err := mb.Attachments(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	want := []email.AttachmentPart{
		{Index: 1, Attachment: email.Attachment{Name: "contract.pdf", ContentType: "application/pdf", Size: 9}},
		{Index: 2, Attachment: email.Attachment{Name: "notes.txt", ContentType: "text/plain", Size: 10}},
		{Index: 3, Attachment: email.Attachment{Name: "damaged.pdf", ContentType: "application/pdf", Size: 3}},
	}
	if !slices.Equal(got, want) {
		t.Errorf("attachments %+v", got)
	}
	if paths := a.paths(); len(paths) != 1 || paths[0] != "GET messages/m1" {
		t.Errorf("requests %q", paths)
	}
}

// ReadAttachment reads a file held apart with messages.attachments.get,
// and a small one from its part.
func TestReadAttachmentReadsTheBytes(t *testing.T) {
	a := attachmentsAPI(t)
	mb, _ := New(acc, allowed, a.opts()...)
	data, err := mb.ReadAttachment(context.Background(), "m1", 1)
	if err != nil || string(data) != "%PDF-1.7\n" {
		t.Fatalf("pdf %q %v", data, err)
	}
	if paths := a.paths(); len(paths) != 2 || paths[1] != "GET messages/m1/attachments/att-pdf" {
		t.Errorf("requests %q", paths)
	}
	data, err = mb.ReadAttachment(context.Background(), "m1", 2)
	if err != nil || string(data) != "The heron." {
		t.Fatalf("text %q %v", data, err)
	}
	for _, index := range []int{0, 4} {
		if _, err := mb.ReadAttachment(context.Background(), "m1", index); !errors.Is(err, email.ErrMessageNotFound) {
			t.Errorf("attachment %d: %v", index, err)
		}
	}
	if _, err := mb.ReadAttachment(context.Background(), "m1", 3); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("damaged: %v", err)
	}
	if _, err := mb.Attachments(context.Background(), "gone"); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := mb.ReadAttachment(context.Background(), "gone", 1); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("gone: %v", err)
	}
}
