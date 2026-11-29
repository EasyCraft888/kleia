package compose_test

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/compose"
)

// render is compose.Render, as the tests read it.
func render(d email.Draft, date time.Time) (sent, copied []byte, id string, err error) {
	r, err := compose.Render(d, date)
	return r.Sent, r.Copy, r.MessageIDHeader, err
}

// TestComposeCopyIsTheSentMessagePlusBcc: both renders share the
// Message-ID, the Date, every header and the body, byte for byte; only the
// copy has the Bcc header.
func TestComposeCopyIsTheSentMessagePlusBcc(t *testing.T) {
	d := email.Draft{
		From: email.Address{Email: "alice@work.test"},
		To:   []email.Address{{Email: "bob@example.test"}}, Cc: []email.Address{{Email: "carol@example.test"}},
		Bcc:     []email.Address{{Email: "dave@example.test"}, {Email: "erin@example.test"}},
		Subject: "Lunch at the café", Text: "See you at the café on Friday — Alice\n" + strings.Repeat("long line ", 20),
	}
	sent, copied, id, err := render(d, time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sent, []byte("Bcc:")) || bytes.Contains(sent, []byte("dave@")) {
		t.Fatalf("the sent message holds the Bcc:\n%s", sent)
	}
	const bcc = "Bcc: <dave@example.test>, <erin@example.test>\r\n"
	if !bytes.Contains(copied, []byte(bcc)) {
		t.Fatalf("the copy has no Bcc header:\n%s", copied)
	}
	if without := bytes.Replace(copied, []byte(bcc), nil, 1); !bytes.Equal(without, sent) {
		t.Errorf("the copy, Bcc aside, differs from the sent message:\ncopy:\n%s\nsent:\n%s", without, sent)
	}
	if !bytes.Contains(sent, []byte("Message-Id: "+id)) {
		t.Errorf("Message-ID %s not in\n%s", id, sent)
	}

	// Without Bcc, the copy is the sent message.
	d.Bcc = nil
	sent, copied, _, err = render(d, time.Now())
	if err != nil || !bytes.Equal(sent, copied) {
		t.Errorf("without Bcc: %v\ncopy:\n%s\nsent:\n%s", err, copied, sent)
	}
}

// TestComposeThreading: a reply carries In-Reply-To and References, the
// same in both renders; 20 ids of the longest length keep every line of
// either render within the 998 octets of RFC 5322, each id whole.
func TestComposeThreading(t *testing.T) {
	refs := make([]string, 0, email.MaxReferences)
	for i := range email.MaxReferences {
		local := fmt.Sprintf("%02d-", i) + strings.Repeat("x", email.MaxMessageIDLength-len("<00-@example.test>"))
		refs = append(refs, "<"+local+"@example.test>")
	}
	d := email.Draft{
		From: email.Address{Email: "alice@work.test"}, To: []email.Address{{Email: "bob@example.test"}},
		Bcc: []email.Address{{Email: "dave@example.test"}}, Subject: "Re: Lunch", Text: "Yes.",
		InReplyTo: refs[len(refs)-1], References: refs,
	}
	sent, copied, _, err := render(d, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for name, msg := range map[string][]byte{"sent": sent, "copy": copied} {
		for i, line := range bytes.Split(msg, []byte("\r\n")) {
			if len(line) > 998 {
				t.Errorf("%s: line %d has %d octets", name, i, len(line))
			}
		}
		r, err := mail.CreateReader(bytes.NewReader(msg))
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Header.MsgIDList("References")
		if err != nil || len(got) != len(refs) {
			t.Fatalf("%s: References %q, %v", name, got, err)
		}
		for i, id := range got {
			if "<"+id+">" != refs[i] {
				t.Errorf("%s: reference %d = %q, want %q", name, i, id, refs[i])
			}
		}
		if irt, err := r.Header.MsgIDList("In-Reply-To"); err != nil || len(irt) != 1 || "<"+irt[0]+">" != d.InReplyTo {
			t.Errorf("%s: In-Reply-To %q, %v", name, irt, err)
		}
	}

	// A new email has neither.
	d.InReplyTo, d.References = "", nil
	sent, _, _, err = render(d, time.Now())
	if err != nil || bytes.Contains(sent, []byte("In-Reply-To")) || bytes.Contains(sent, []byte("References")) {
		t.Errorf("new email: %v\n%s", err, sent)
	}
}

// TestComposeWithoutAttachmentsIsOneTextPart: no attachment, the same
// single text/plain message as ever.
func TestComposeWithoutAttachmentsIsOneTextPart(t *testing.T) {
	d := email.Draft{From: email.Address{Email: "alice@work.test"}, To: []email.Address{{Email: "bob@example.test"}}, Subject: "Hi", Text: "Hello"}
	sent, _, _, err := render(d, time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(sent, []byte("Content-Type: text/plain; charset=utf-8\r\n")) || bytes.Contains(sent, []byte("multipart")) {
		t.Errorf("not a single text part:\n%s", sent)
	}
}

// TestComposeAttachments: multipart/mixed, the text first, each file in
// base64 with its name (RFC 2231 when not ASCII); the copy is the message
// sent plus its Bcc header, byte for byte, boundary included.
func TestComposeAttachments(t *testing.T) {
	pdf := []byte("%PDF-1.4 " + strings.Repeat("report ", 40))
	d := email.Draft{
		From: email.Address{Email: "alice@work.test"}, To: []email.Address{{Email: "bob@example.test"}},
		Bcc: []email.Address{{Email: "dave@example.test"}}, Subject: "Report", Text: "Ci-joint — Alice",
		Attachments: []email.OutgoingAttachment{
			{Name: "report.pdf", ContentType: "application/pdf", Content: pdf},
			{Name: "Compte rendu – été.txt", ContentType: "text/plain; charset=utf-8", Content: []byte("été")},
		},
	}
	sent, copied, _, err := render(d, time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	const bcc = "Bcc: <dave@example.test>\r\n"
	if without := bytes.Replace(copied, []byte(bcc), nil, 1); !bytes.Equal(without, sent) || bytes.Equal(copied, sent) {
		t.Errorf("the copy, Bcc aside, differs from the sent message:\ncopy:\n%s\nsent:\n%s", copied, sent)
	}
	if !bytes.Contains(sent, []byte(`filename*=utf-8''Compte%20rendu%20%E2%80%93%20%C3%A9t%C3%A9.txt`)) {
		t.Errorf("no RFC 2231 file name:\n%s", sent)
	}
	msg, err := mail.CreateReader(bytes.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	if mt, _, _ := msg.Header.ContentType(); mt != "multipart/mixed" {
		t.Fatalf("content type %q", mt)
	}
	text, err := msg.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := text.Header.(*mail.InlineHeader); !ok {
		t.Fatal("the first part is not the text")
	}
	body, _ := io.ReadAll(text.Body)
	if string(body) != d.Text {
		t.Errorf("text %q", body)
	}
	for _, want := range d.Attachments {
		p, err := msg.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		h, ok := p.Header.(*mail.AttachmentHeader)
		if !ok {
			t.Fatalf("%s is not an attachment", want.Name)
		}
		name, _ := h.Filename()
		content, _ := io.ReadAll(p.Body)
		if name != want.Name || h.Get("Content-Transfer-Encoding") != "base64" || !bytes.Equal(content, want.Content) {
			t.Errorf("attachment %q (%s): %q", name, h.Get("Content-Transfer-Encoding"), content)
		}
	}
	// Long names, as long as a file system allows, are written in RFC 2231
	// continuations and read back whole.
	for _, long := range []string{strings.Repeat("報", 200) + ".pdf", strings.Repeat("a", 251) + ".pdf"} {
		d.Attachments = []email.OutgoingAttachment{{Name: long, ContentType: "application/pdf", Content: pdf}}
		sent, _, _, err := render(d, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(sent), "\r\n") {
			if len(line) > 998 {
				t.Fatalf("a line of %d octets", len(line))
			}
		}
		msg, err := mail.CreateReader(bytes.NewReader(sent))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = msg.NextPart() // the text
		p, err := msg.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		h, ok := p.Header.(*mail.AttachmentHeader)
		if !ok {
			t.Fatal("not an attachment")
		}
		if !strings.Contains(h.Get("Content-Disposition"), "filename*1*=") {
			t.Errorf("no RFC 2231 continuation: %q", h.Get("Content-Disposition"))
		}
		if name, err := h.Filename(); err != nil || name != long {
			t.Errorf("long name read back as %q (%v)", name, err)
		}
	}
	d.Attachments = []email.OutgoingAttachment{{Name: "report.pdf", ContentType: "application/pdf", Content: pdf}}

	// One boundary per message: two renders differ.
	again, _, _, _ := render(d, time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC))
	if bytes.Equal(again, sent) {
		t.Error("two messages share their boundary and message id")
	}
}
