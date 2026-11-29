// Package compose renders every outgoing message of the email module, for
// every adapter that sends (SMTP, Gmail): one text/plain UTF-8 message, or,
// with attachments, a multipart/mixed message of that text and each file
// in base64 (ADR 0085); its threading for a reply (ADR 0026), and the
// sender's own copy with its Bcc header (ADR 0024).
package compose

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"strings"
	"time"

	"github.com/emersion/go-message"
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
// quoted-printable. With attachments, the message is multipart/mixed: that
// text part first, then each file in base64, Content-Disposition attachment
// with its file name (RFC 2231 when not ASCII), under one random boundary
// shared by the message sent and the copy. Bcc is never written in the message sent: it only exists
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
	write := func(h mail.Header) ([]byte, error) { return render(h, d.Text) }
	if len(d.Attachments) == 0 {
		h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	} else {
		b, err := boundary()
		if err != nil {
			return Rendered{}, err
		}
		h.SetContentType("multipart/mixed", map[string]string{"boundary": b})
		write = func(h mail.Header) ([]byte, error) { return renderMixed(h, d.Text, d.Attachments) }
	}

	sent, err := write(h)
	if err != nil {
		return Rendered{}, err
	}
	copied := sent
	if len(d.Bcc) > 0 {
		withBcc := h.Copy()
		withBcc.SetAddressList("Bcc", list(d.Bcc))
		if copied, err = write(withBcc); err != nil {
			return Rendered{}, err
		}
	}
	return Rendered{Sent: sent, Copy: copied, MessageIDHeader: "<" + msgID + ">"}, nil
}

// renderMixed writes one multipart/mixed message of header h, whose
// Content-Type holds its boundary: the plain-text body, then each
// attachment.
func renderMixed(h mail.Header, text string, files []email.OutgoingAttachment) ([]byte, error) {
	var buf bytes.Buffer
	w, err := message.CreateWriter(&buf, h.Header)
	if err != nil {
		return nil, fmt.Errorf("email: compose the message: %w", err)
	}
	var th message.Header
	th.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	th.Set("Content-Transfer-Encoding", "quoted-printable")
	if err := writePart(w, th, []byte(text)); err != nil {
		return nil, err
	}
	for _, f := range files {
		disposition := attachmentDisposition(f.Name)
		var ah message.Header
		ah.Set("Content-Type", f.ContentType)
		ah.Set("Content-Disposition", disposition)
		ah.Set("Content-Transfer-Encoding", "base64")
		if err := writePart(w, ah, f.Content); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("email: compose the message: %w", err)
	}
	if !bytes.HasSuffix(buf.Bytes(), []byte("\r\n")) {
		buf.WriteString("\r\n")
	}
	return buf.Bytes(), nil
}

// maxParamLen bounds a parameter of the Content-Disposition written on one
// line: the header folds at the spaces between its parameters, well under
// the 998 octets of a line (RFC 5322 §2.1.1).
const maxParamLen = 64

// attachmentDisposition is the Content-Disposition of an attachment: its
// file name quoted, or RFC 2231 encoded when not ASCII; a long one in RFC
// 2231 continuations (filename*0*, filename*1*…, the first naming utf-8),
// each segment
// short and cut between whole encoded octets, so that folding never splits
// a token and the name is never lost.
func attachmentDisposition(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" &&
		len(strings.TrimPrefix(v, "attachment; ")) <= maxParamLen {
		return v
	}
	var b strings.Builder
	b.WriteString("attachment")
	seg, n := "utf-8''", 0
	flush := func() {
		fmt.Fprintf(&b, "; filename*%d*=%s", n, seg)
		seg, n = "", n+1
	}
	for i := 0; i < len(name); i++ {
		enc := string(name[i])
		if !attrChar(name[i]) {
			enc = fmt.Sprintf("%%%02X", name[i])
		}
		if len(seg)+len(enc) > maxParamLen {
			flush()
		}
		seg += enc
	}
	flush()
	return b.String()
}

// attrChar tells an octet RFC 2231 writes as it is in an extended value
// (attribute-char of RFC 5987: letters, digits and !#$&+-.^_`|~).
func attrChar(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
}

// writePart writes one part of header h and content data, encoded as h
// says.
func writePart(w *message.Writer, h message.Header, data []byte) error {
	pw, err := w.CreatePart(h)
	if err != nil {
		return fmt.Errorf("email: compose the message: %w", err)
	}
	if _, err := pw.Write(data); err != nil {
		return fmt.Errorf("email: compose the message: %w", err)
	}
	if err := pw.Close(); err != nil {
		return fmt.Errorf("email: compose the message: %w", err)
	}
	return nil
}

// boundary is 24 random bytes in hex: one per message, so the copy is the
// message sent byte for byte, its Bcc header aside.
func boundary() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("email: boundary: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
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
