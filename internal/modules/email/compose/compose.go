// Package compose renders every outgoing message of the email module, for
// every adapter that sends (SMTP, Gmail): one text/plain UTF-8 message, its
// threading for a reply (ADR 0019), and the sender's own copy with its Bcc
// header (ADR 0017).
package compose

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Rendered is a message rendered for sending.
type Rendered struct {
	// Sent is the message as sent: no Bcc header. The Gmail adapter submits
	// Copy instead, because the API takes the recipients from the headers
	// and removes Bcc before delivery.
	Sent []byte
	// Copy is the sender's own copy: Sent plus the Bcc header, when there is
	// one.
	Copy []byte
	// MessageIDHeader is the Message-ID header, angle brackets included.
	MessageIDHeader string
}

// Render writes the message: headers From, To, Cc, Subject (RFC 2047 when
// not ASCII), Date, Message-ID, In-Reply-To and References for a reply
// (folded at their spaces), MIME-Version and one text/plain UTF-8 part,
// quoted-printable. Bcc is never written in the message sent: it only exists
// in the envelope. The copy is the sender's own (the Sent folder): the same
// header plus Bcc when there is one, the same body, byte for byte. The Gmail
// adapter submits the copy, because the API takes the recipients from the
// headers and removes Bcc before delivery. The draft is checked by the
// caller.
func Render(d email.Draft, date time.Time) (Rendered, error) {
	var h mail.Header
	h.SetAddressList("From", []*mail.Address{{Name: d.From.Name, Address: d.From.Email}})
	if len(d.To) > 0 {
		h.SetAddressList("To", list(d.To))
	}
	if len(d.Cc) > 0 {
		h.SetAddressList("Cc", list(d.Cc))
	}
	h.SetSubject(d.Subject)
	h.SetDate(date)
	msgID, err := messageID(domain(d.From.Email))
	if err != nil {
		return Rendered{}, err
	}
	h.SetMessageID(msgID)
	if d.InReplyTo != "" {
		h.SetMsgIDList("In-Reply-To", []string{bare(d.InReplyTo)})
	}
	if len(d.References) > 0 {
		ids := make([]string, 0, len(d.References))
		for _, r := range d.References {
			ids = append(ids, bare(r))
		}
		h.SetMsgIDList("References", ids)
	}
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})

	sent, err := render(h, d.Text)
	if err != nil {
		return Rendered{}, err
	}
	copied := sent
	if len(d.Bcc) > 0 {
		withBcc := h.Copy()
		withBcc.SetAddressList("Bcc", list(d.Bcc))
		if copied, err = render(withBcc, d.Text); err != nil {
			return Rendered{}, err
		}
	}
	return Rendered{Sent: sent, Copy: copied, MessageIDHeader: "<" + msgID + ">"}, nil
}

// render writes one message of header h and the plain-text body text.
func render(h mail.Header, text string) ([]byte, error) {
	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, fmt.Errorf("email: compose the message: %w", err)
	}
	if _, err := io.WriteString(w, text); err != nil {
		return nil, fmt.Errorf("email: compose the message: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("email: compose the message: %w", err)
	}
	// The message ends with a line break, as DATA would end it: the bytes
	// composed are the bytes the server receives, and the copy saved.
	if !bytes.HasSuffix(buf.Bytes(), []byte("\r\n")) {
		buf.WriteString("\r\n")
	}
	return buf.Bytes(), nil
}

// bare is a message id without its angle brackets, as SetMsgIDList takes
// it.
func bare(id string) string {
	return strings.TrimSuffix(strings.TrimPrefix(id, "<"), ">")
}

func list(as []email.Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(as))
	for _, a := range as {
		out = append(out, &mail.Address{Name: a.Name, Address: a.Email})
	}
	return out
}

// domain is the part of an address after its last "@".
func domain(address string) string {
	i := strings.LastIndexByte(address, '@')
	if i < 0 {
		return ""
	}
	return address[i+1:]
}

// messageID is 16 random bytes in hex, at the domain of the sender: never
// the machine's host name, which would leak it.
func messageID(domain string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("email: message id: %w", err)
	}
	return hex.EncodeToString(b[:]) + "@" + domain, nil
}
