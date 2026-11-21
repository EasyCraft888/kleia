package smtp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"time"

	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/modules/email"
)

// compose writes the message: headers From, To, Cc, Subject (RFC 2047 when
// not ASCII), Date, Message-ID, MIME-Version and one text/plain UTF-8 part,
// quoted-printable. Bcc is never written: it only exists in the envelope.
// It returns the message and its Message-ID header.
func compose(d email.Draft, date time.Time) ([]byte, string, error) {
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
	id, err := messageID(domain(d.From.Email))
	if err != nil {
		return nil, "", err
	}
	h.SetMessageID(id)
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})

	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, "", fmt.Errorf("email: compose the message: %w", err)
	}
	if _, err := io.WriteString(w, d.Text); err != nil {
		return nil, "", fmt.Errorf("email: compose the message: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("email: compose the message: %w", err)
	}
	return buf.Bytes(), "<" + id + ">", nil
}

func list(as []email.Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(as))
	for _, a := range as {
		out = append(out, &mail.Address{Name: a.Name, Address: a.Email})
	}
	return out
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
