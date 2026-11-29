package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptrace"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/compose"
)

// ThreadLookupTimeout bounds the search of the original's Gmail thread,
// before a reply is sent: past it, the reply is sent without a thread, its
// headers still threading it.
const ThreadLookupTimeout = 5 * time.Second

// Sender sends from one Gmail account.
type Sender struct {
	c   *client
	acc email.Account
}

var _ email.Sender = (*Sender)(nil)

// NewSender returns the sending side of a Gmail account (acc.OAuth set).
// It does not connect.
func NewSender(acc email.Account, tokens Tokens, opts ...Option) (*Sender, error) {
	c, err := newClient(acc, tokens, opts)
	if err != nil {
		return nil, err
	}
	return &Sender{c: c, acc: acc}, nil
}

// Check is the connection test of the sending side: a valid token granted
// gmail.send. It never sends.
func (s *Sender) Check(ctx context.Context) error {
	tok, err := s.c.tokens.Token(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	if !tok.Granted(ScopeSend) {
		return email.ErrSendNotGranted
	}
	return nil
}

// Send implements email.Sender: the message rendered by email/compose,
// attachments included, uploaded once to messages.send (uploadType
// multipart: its JSON metadata, then the message as message/rfc822), in the
// original's thread for a reply. Its Bcc header is given to Gmail, which
// delivers to it and removes it from what it delivers. A failure once the
// request is written leaves the outcome unknown: it is never retried.
func (s *Sender) Send(ctx context.Context, d email.Draft) (email.Receipt, error) {
	if err := s.check(d); err != nil {
		return email.Receipt{}, err
	}
	tok, err := s.c.tokens.Token(ctx)
	if err != nil {
		return email.Receipt{}, err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	if !tok.Granted(ScopeSend) {
		return email.Receipt{}, email.ErrSendNotGranted
	}
	msg, err := compose.Render(d, s.c.now())
	if err != nil {
		return email.Receipt{}, fmt.Errorf("gmail: %w", err)
	}
	var thread string
	if d.InReplyTo != "" {
		thread = s.thread(ctx, d.InReplyTo)
	}
	data, contentType, err := uploadBody(thread, msg.Copy)
	if err != nil {
		return email.Receipt{}, err
	}
	var written atomic.Bool
	r := request{
		method: http.MethodPost, path: "messages/send", query: url.Values{"uploadType": {"multipart"}},
		body: data, upload: true, contentType: contentType,
	}
	err = s.c.do(ctx, r, nil, func() { written.Store(true) })
	if err != nil {
		return email.Receipt{}, sendError(err, written.Load())
	}
	return email.Receipt{MessageIDHeader: msg.MessageIDHeader, Copy: msg.Copy}, nil
}

// uploadBody is the multipart/related body of a multipart upload: the JSON
// metadata (the thread, when there is one), then the message, as it is.
func uploadBody(thread string, raw []byte) ([]byte, string, error) {
	meta := struct {
		ThreadID string `json:"threadId,omitempty"`
	}{ThreadID: thread}
	data, err := json.Marshal(meta)
	if err != nil {
		return nil, "", fmt.Errorf("gmail: %w", err)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	parts := []struct {
		contentType string
		body        []byte
	}{{"application/json; charset=UTF-8", data}, {"message/rfc822", raw}}
	for _, p := range parts {
		pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {p.contentType}})
		if err != nil {
			return nil, "", fmt.Errorf("gmail: %w", err)
		}
		if _, err := pw.Write(p.body); err != nil {
			return nil, "", fmt.Errorf("gmail: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("gmail: %w", err)
	}
	return buf.Bytes(), mime.FormatMediaType("multipart/related", map[string]string{"boundary": w.Boundary()}), nil
}

// thread is the Gmail thread of the message whose Message-ID is id, or ""
// when it cannot be found in time.
func (s *Sender) thread(ctx context.Context, id string) string {
	ctx, cancel := context.WithTimeout(ctx, ThreadLookupTimeout)
	defer cancel()
	q := url.Values{"q": {"rfc822msgid:" + strings.Trim(id, "<>")}, "maxResults": {"1"}}
	var page struct {
		Messages []struct {
			ThreadID string `json:"threadId"`
		} `json:"messages"`
	}
	if err := s.c.do(ctx, request{method: http.MethodGet, path: "messages", query: q}, &page, nil); err != nil || len(page.Messages) == 0 {
		return ""
	}
	if t := page.Messages[0].ThreadID; messageIDRe.MatchString(t) {
		return t
	}
	return ""
}

// sendError classifies a failed send. A refusal of the API is final: a
// refused token, scope or message sent nothing, nor did a throttled (429)
// or unavailable (503) API, which is unreachable. Any other 5xx, a broken
// connection or a cancelled context once the request is written may have
// sent it: the outcome is unknown.
func sendError(err error, written bool) error {
	var se *statusError
	if errors.As(err, &se) {
		switch {
		case se.status == http.StatusUnauthorized:
			return fmt.Errorf("%w: %w", email.ErrAuthFailed, err)
		case se.status == http.StatusForbidden && insufficientScope(se):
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

// insufficientScope tells whether a 403 is a missing scope, from Google's
// own signals only: the WWW-Authenticate challenge, the error's reason or
// its message. Any other 403 (an API disabled, a policy) is a refusal.
func insufficientScope(se *statusError) bool {
	if strings.Contains(se.authenticate, `error="insufficient_scope"`) {
		return true
	}
	for _, d := range se.body.Error.Details {
		if d.Reason == "ACCESS_TOKEN_SCOPE_INSUFFICIENT" {
			return true
		}
	}
	return strings.Contains(strings.ToLower(se.body.Error.Message), "insufficient authentication scopes")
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
		return errors.New("gmail: the sender is not the account's address")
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
