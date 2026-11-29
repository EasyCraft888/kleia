package outlook

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"net/mail"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/compose"
)

// Sender sends from one Outlook account.
type Sender struct {
	c   *client
	acc email.Account
}

var _ email.Sender = (*Sender)(nil)

// NewSender returns the sending side of an Outlook account (acc.OAuth set).
// It does not connect.
func NewSender(acc email.Account, tokens Tokens, opts ...Option) (*Sender, error) {
	c, err := newClient(acc, tokens, opts)
	if err != nil {
		return nil, err
	}
	return &Sender{c: c, acc: acc}, nil
}

// Check is the connection test of the sending side: a valid token granted
// Mail.Send. It never sends.
func (s *Sender) Check(ctx context.Context) error {
	tok, err := s.c.tokens.Token(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	if !tok.Granted(ScopeMailSend) {
		return email.ErrSendNotGranted
	}
	return nil
}

// Send implements email.Sender: the message rendered by email/compose,
// attachments included, given once to sendMail as MIME (base64,
// text/plain). The MIME holds the Bcc header: Graph takes the recipients
// from the headers, and Exchange removes Bcc before delivery. An email with
// attachments whose request would be over email.MaxSendMailRequest is
// refused, nothing sent (ADR 0085). The Message-ID returned is the one
// composed. A failure once the request is written leaves the outcome
// unknown: it is never retried.
func (s *Sender) Send(ctx context.Context, d email.Draft) (email.Receipt, error) {
	if err := s.check(d); err != nil {
		return email.Receipt{}, err
	}
	tok, err := s.c.tokens.Token(ctx)
	if err != nil {
		return email.Receipt{}, err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	if !tok.Granted(ScopeMailSend) {
		return email.Receipt{}, email.ErrSendNotGranted
	}
	msg, err := compose.Render(d, s.c.now())
	if err != nil {
		return email.Receipt{}, fmt.Errorf("outlook: %w", err)
	}
	body := []byte(base64.StdEncoding.EncodeToString(msg.Copy))
	if size := int64(len(body)); len(d.Attachments) > 0 && size > email.MaxSendMailRequest {
		return email.Receipt{}, fmt.Errorf("outlook: %w", email.TooLargeForAccount(size, email.MaxSendMailRequest))
	}
	var written atomic.Bool
	r := request{method: http.MethodPost, path: "sendMail", body: body, contentType: "text/plain"}
	if err := s.c.do(ctx, r, nil, func() { written.Store(true) }); err != nil {
		return email.Receipt{}, sendError(err, written.Load())
	}
	return email.Receipt{MessageIDHeader: msg.MessageIDHeader, Copy: msg.Copy}, nil
}

// sendError classifies a failed send. A refusal of Graph is final: a
// refused token, permission or message sent nothing, nor did a throttled
// (429) or unavailable (503) Graph, which is unreachable. Any other 5xx, a
// broken connection or a cancelled context once the request is written may
// have sent it: the outcome is unknown.
func sendError(err error, written bool) error {
	var se *statusError
	if errors.As(err, &se) {
		switch {
		case se.status == http.StatusUnauthorized:
			return fmt.Errorf("%w: %w", email.ErrAuthFailed, err)
		case se.status == http.StatusForbidden && notGranted(se):
			return fmt.Errorf("%w: %w", email.ErrSendNotGranted, err)
		case se.status == http.StatusTooManyRequests, se.status == http.StatusServiceUnavailable:
			return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
		case se.status >= http.StatusInternalServerError && written:
			return fmt.Errorf("%w: %w", email.ErrOutcomeUnknown, err)
		case se.status >= http.StatusInternalServerError:
			return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
		}
		return fmt.Errorf("%w: %w", email.ErrSendRefused, err)
	}
	if written {
		return fmt.Errorf("%w: %w", email.ErrOutcomeUnknown, err)
	}
	return err
}

// notGranted tells whether a 403 is the missing permission to send:
// Graph's ErrorAccessDenied, or an insufficient_scope challenge. Any other
// 403 (a send-as refusal, a disabled mailbox) is a refusal.
func notGranted(se *statusError) bool {
	return se.code == "ErrorAccessDenied" || strings.Contains(se.authenticate, `error="insufficient_scope"`)
}

// traced calls wrote once the request is written, if set.
func traced(ctx context.Context, wrote func()) context.Context {
	if wrote == nil {
		return ctx
	}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				wrote()
			}
		},
	})
}

// check validates the draft: the sender is the account's address, no line
// break in a header, the threading of a valid form, at least one recipient,
// each a bare address.
func (s *Sender) check(d email.Draft) error {
	if !strings.EqualFold(d.From.Email, s.acc.Address) {
		return errors.New("outlook: the sender is not the account's address")
	}
	if strings.ContainsAny(d.Subject, "\r\n") || strings.ContainsAny(d.From.Name, "\r\n") {
		return fmt.Errorf("%w: line break in a header", email.ErrInvalidDraft)
	}
	if (d.InReplyTo != "" && !email.ValidMessageID(d.InReplyTo)) ||
		slices.ContainsFunc(d.References, func(id string) bool { return !email.ValidMessageID(id) }) {
		return fmt.Errorf("%w: invalid message id in the threading", email.ErrInvalidDraft)
	}
	if len(d.Recipients()) == 0 {
		return fmt.Errorf("%w: no recipient", email.ErrInvalidDraft)
	}
	for _, list := range [][]email.Address{d.To, d.Cc, d.Bcc} {
		for _, a := range list {
			if !plainAddress(a.Email) || strings.ContainsAny(a.Name, "\r\n") {
				return fmt.Errorf("%w: invalid recipient address", email.ErrInvalidDraft)
			}
		}
	}
	return nil
}

// plainAddress tells whether s is a bare address, local@domain.
func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && strings.Contains(s, "@")
}
