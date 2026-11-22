package smtp

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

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
	sent, copied, id, err := compose(d, time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC))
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
	sent, copied, _, err = compose(d, time.Now())
	if err != nil || !bytes.Equal(sent, copied) {
		t.Errorf("without Bcc: %v\ncopy:\n%s\nsent:\n%s", err, copied, sent)
	}
}
