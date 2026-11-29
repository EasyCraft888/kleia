package outlook

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
)

// attachedDraft is the draft with one file of n bytes.
func attachedDraft(n int) email.Draft {
	d := draft
	d.Attachments = []email.OutgoingAttachment{{
		Name: "report.pdf", ContentType: "application/pdf", Content: bytes.Repeat([]byte("%"), n),
	}}
	return d
}

func TestSendGivesGraphTheAttachmentsInTheMIME(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	s, _ := NewSender(acc, allowed, g.opts()...)
	d := attachedDraft(0)
	d.Attachments[0].Content = []byte("%PDF-1.4 Q3 report")
	rec, err := s.Send(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if calls := g.calls(); len(calls) != 1 || calls[0] != "POST /sendMail" {
		t.Fatalf("calls %q: one sendMail, no draft, no upload session", calls)
	}
	raw, err := base64.StdEncoding.DecodeString(g.body(0))
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 Q3 report"))
	if string(raw) != string(rec.Copy) || !strings.Contains(string(raw), "multipart/mixed") ||
		!strings.Contains(string(raw), `filename=report.pdf`) || !strings.Contains(string(raw), encoded) {
		t.Errorf("MIME given:\n%s", raw)
	}
}

// TestSendRefusesARequestOverTheDirectSendLimit: the real request is
// checked again, whatever Prepare estimated; nothing is sent.
func TestSendRefusesARequestOverTheDirectSendLimit(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	s, _ := NewSender(acc, allowed, g.opts()...)
	// 3 MiB of base64 of base64 (and its line breaks): 9/16 of it in the
	// file is already over.
	n := int(email.MaxSendMailRequest) * 9 / 16
	_, err := s.Send(context.Background(), attachedDraft(n))
	if !errors.Is(err, email.ErrAttachmentsTooLargeForAccount) {
		t.Fatalf("a request over the limit: %v", err)
	}
	coded := email.ErrorCode("office", err)
	if coded == nil || coded.Code != errcode.EmailAttachmentsTooLargeForAccount || coded.Params["account"] != "office" ||
		coded.Params["limit"] != "3145728" {
		t.Fatalf("code %+v", coded)
	}
	if size, err := strconv.ParseInt(coded.Params["size"], 10, 64); err != nil || size <= email.MaxSendMailRequest {
		t.Errorf("size %q, want the request's, over the limit", coded.Params["size"])
	}
	if n := len(g.calls()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
	// 1.6 MiB: sent.
	if _, err := s.Send(context.Background(), attachedDraft(1600<<10)); err != nil {
		t.Errorf("a request under the limit: %v", err)
	}
}

// TestSendWithAttachmentsAfterTheBodyIsWrittenIsOutcomeUnknown: an email
// with attachments is never retried either.
func TestSendWithAttachmentsAfterTheBodyIsWrittenIsOutcomeUnknown(t *testing.T) {
	var n int
	var mu sync.Mutex
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		_ = conn.Close()
	})
	s, _ := NewSender(acc, allowed, g.opts()...)
	if _, err := s.Send(context.Background(), attachedDraft(64<<10)); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("broken after the body: %v", err)
	}
	if n != 1 {
		t.Errorf("%d attempts, want one", n)
	}
}
