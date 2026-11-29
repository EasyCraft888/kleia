package email

import (
	"context"
	"errors"
	"strings"
)

// Sender sends mail from one account. Unlike Mailbox, it acts on the world:
// it is only reached through the email.send tool, behind the user's
// approval.
type Sender interface {
	// Send sends the draft once, all or nothing: a recipient the server
	// refuses sends nothing (ErrSendRefused). It never retries: SMTP is not
	// idempotent, a retry may send the message twice.
	Send(ctx context.Context, d Draft) (Receipt, error)
}

// Draft is a plain-text message to send. From is the account's address,
// never the model's choice. Bcc recipients receive the message but never
// appear in its headers. A reply carries its threading, computed by this
// package from the original's headers (ADR 0026): InReplyTo and References
// are message ids, angle brackets included, of a valid form
// (ValidMessageID). Attachments are files of the user's allowed folders,
// read by email.send once the user approved them (ADR 0085); every Sender
// sends them, and refuses a draft it cannot send with all of them, never
// sends it without them.
type Draft struct {
	From        Address
	To, Cc, Bcc []Address
	Subject     string
	Text        string
	InReplyTo   string
	References  []string
	Attachments []OutgoingAttachment
}

// OutgoingAttachment is a file sent with a draft: its name (the file's,
// without its folder), its media type, found from its content, and its
// bytes. Attachment describes the attachments of the mail read.
type OutgoingAttachment struct {
	Name        string
	ContentType string
	Content     []byte
}

// Recipients is the envelope of the draft: To, Cc and Bcc, in this order,
// each address once (compared without case).
func (d Draft) Recipients() []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]Address{d.To, d.Cc, d.Bcc} {
		for _, a := range list {
			key := strings.ToLower(a.Email)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, a.Email)
		}
	}
	return out
}

// Receipt is what the server accepted.
type Receipt struct {
	// MessageIDHeader is the Message-ID header of the sent message, angle
	// brackets included (RFC 5322).
	MessageIDHeader string
	// Copy is the message as sent, plus its Bcc header: the sender's own
	// copy, saved in the Sent folder, never sent.
	Copy []byte
}

// Errors of the Sender port. Implementations wrap them with %w.
var (
	// ErrSendRefused: the server refused a recipient or the message; nothing
	// was sent.
	ErrSendRefused = errors.New("email: the server refused the email, nothing was sent")
	// ErrInvalidDraft: the draft cannot be sent as is (no recipient, a line
	// break in the subject or an address).
	ErrInvalidDraft = errors.New("email: invalid email")
	// ErrOutcomeUnknown: the server did not confirm in time, or the
	// connection broke once the message was handed over. SMTP is not
	// idempotent: the email may have been sent, and is never sent again.
	ErrOutcomeUnknown = errors.New("email: the server did not answer in time, the outcome is unknown: " +
		"the email may have been sent; do not send it again without asking the user")
)
