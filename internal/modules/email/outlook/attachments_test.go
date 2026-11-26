package outlook

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The attachments of the index are the file attachments that are not
// inline, ranked in Graph's order; an attached message has no bytes.
func TestAttachmentsListsTheFilesNotInline(t *testing.T) {
	g := newGraph(t, serveFixture(t, "attachments_index.json"))
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.Attachments(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=")
	if err != nil {
		t.Fatal(err)
	}
	want := []email.AttachmentPart{
		{Index: 1, Attachment: email.Attachment{Name: "invoice.pdf", ContentType: "application/pdf", Size: 52113}},
		{Index: 2, Attachment: email.Attachment{Name: "notes.txt", ContentType: "text/plain", Size: 12}},
	}
	if !slices.Equal(got, want) {
		t.Errorf("attachments %+v", got)
	}
	if calls := g.calls(); len(calls) != 1 ||
		calls[0] != "GET /messages/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=/attachments?$select=id%2Cname%2CcontentType%2Csize%2CisInline" {
		t.Errorf("calls %q", calls)
	}
}

// ReadAttachment reads one attachment's contentBytes, by its id.
func TestReadAttachmentReadsItsContentBytes(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/attachments") {
			serveFixture(t, "attachments_index.json")(w, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"@odata.type": fileAttachment, "name": "notes.txt", "contentBytes": "VGhlIGhlcm9uLg==",
		})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	data, err := mb.ReadAttachment(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=", 2)
	if err != nil || string(data) != "The heron." {
		t.Fatalf("%q %v", data, err)
	}
	calls := g.calls()
	if len(calls) != 2 || calls[1] != "GET /messages/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=/attachments/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=-notes" {
		t.Errorf("calls %q", calls)
	}
	if _, err := mb.ReadAttachment(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=", 3); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("no attachment 3: %v", err)
	}
}

// A message gone is not found; damaged bytes are not read.
func TestAttachmentErrors(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/attachments") {
			serveFixture(t, "attachments_index.json")(w, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"contentBytes": "not base64!"})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	if _, err := mb.ReadAttachment(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=", 1); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("damaged: %v", err)
	}
	if _, err := mb.Attachments(context.Background(), "not an id!"); !errors.Is(err, email.ErrInvalidMessageID) {
		t.Errorf("id: %v", err)
	}
	gone := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusNotFound, nil) })
	mb, _ = New(acc, allowed, gone.opts()...)
	if _, err := mb.ReadAttachment(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=", 1); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("gone: %v", err)
	}
}

// The attachments follow @odata.nextLink, on Graph's host only.
func TestAttachmentsFollowTheNextPages(t *testing.T) {
	var g *graph
	g = newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		file := func(id, name string) map[string]any {
			return map[string]any{"@odata.type": fileAttachment, "id": id, "name": name, "contentType": "application/pdf", "size": 1}
		}
		switch r.URL.Query().Get("page") {
		case "":
			writeJSON(w, http.StatusOK, map[string]any{"value": []any{file("a", "a.pdf")}, "@odata.nextLink": g.URL + "/v1.0/me/next?page=2"})
		case "2":
			writeJSON(w, http.StatusOK, map[string]any{"value": []any{file("b", "b.pdf")}, "@odata.nextLink": "https://evil.example/next?page=3"})
		}
	})
	mb, _ := New(acc, allowed, g.opts()...)
	if _, err := mb.Attachments(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old="); !errors.Is(err, errOffHost) {
		t.Fatalf("off host: %v", err)
	}
	g.handle = func(w http.ResponseWriter, r *http.Request) {
		file := map[string]any{"@odata.type": fileAttachment, "id": "x", "name": r.URL.Query().Get("page") + ".pdf", "size": 1}
		if r.URL.Query().Get("page") == "" {
			writeJSON(w, http.StatusOK, map[string]any{"value": []any{file}, "@odata.nextLink": g.URL + "/v1.0/me/next?page=2"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"value": []any{file}})
	}
	got, err := mb.Attachments(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=")
	if err != nil || len(got) != 2 || got[0].Name != ".pdf" || got[1].Name != "2.pdf" || got[1].Index != 2 {
		t.Errorf("%+v %v", got, err)
	}
}
