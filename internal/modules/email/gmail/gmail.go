// Package gmail is the Gmail adapter of the email.Mailbox and email.Sender
// ports, over the Gmail REST API v1 and net/http (ADR 0027).
//
// Every request carries an access token from the account's oauth.Source;
// the adapter never sees the refresh token. It only looks: it never calls
// messages.modify nor any request that changes a mailbox, and never
// downloads an attachment, which it describes from the message's structure.
// Sending uploads the message rendered by email/compose to messages.send,
// through the API's multipart upload endpoint (ADR 0085), once: it is never
// retried. Gmail files what it sends in the Sent folder
// itself. Subjects, bodies and the API's texts are never logged.
package gmail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
)

// BaseURL is the Gmail API of the signed-in user.
const BaseURL = "https://gmail.googleapis.com/gmail/v1/users/me"

// UploadURL is the Gmail API's media upload endpoint of the signed-in
// user: a message sent through it is not capped as a JSON body is.
const UploadURL = "https://gmail.googleapis.com/upload/gmail/v1/users/me"

// maxResponse bounds the body of one answer of the API: a message in full
// format holds its text and HTML parts, never its attachments.
const maxResponse = 16 * email.MaxPartBytes

// Gmail scopes: reading, and sending (ADR 0027).
const (
	ScopeRead = "https://www.googleapis.com/auth/gmail.readonly"
	ScopeSend = "https://www.googleapis.com/auth/gmail.send"
)

// Scopes are the scopes a Gmail account signs in with.
var Scopes = []string{ScopeRead, ScopeSend}

// Tokens hands out the account's access tokens (*oauth.Source).
type Tokens interface {
	Token(ctx context.Context) (oauth.Token, error)
}

// client is the Gmail API for one account.
type client struct {
	base   string
	upload string
	http   *http.Client
	tokens Tokens
	now    func() time.Time
	// sleep waits d, or until ctx is done: the wait before a batch's
	// throttled requests are sent again.
	sleep func(ctx context.Context, d time.Duration) error
}

// Option configures the adapter (tests only).
type Option func(*client)

// WithBaseURL sets the API's base URL, …/gmail/v1/users/me.
func WithBaseURL(u string) Option { return func(c *client) { c.base = u } }

// WithUploadURL sets the API's upload URL, …/upload/gmail/v1/users/me.
func WithUploadURL(u string) Option { return func(c *client) { c.upload = u } }

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) Option {
	return func(c *client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithClock sets the clock that dates the messages sent.
func WithClock(now func() time.Time) Option {
	return func(c *client) {
		if now != nil {
			c.now = now
		}
	}
}

// requestTimeout bounds one request when the caller's context has no
// deadline.
const requestTimeout = 60 * time.Second

// withSleep replaces the wait between a batch's attempts (tests only).
func withSleep(s func(context.Context, time.Duration) error) Option {
	return func(c *client) { c.sleep = s }
}

// sleep waits d, or returns ctx's error when it is done first.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller's own cancellation
	case <-t.C:
		return nil
	}
}

func newClient(acc email.Account, tokens Tokens, opts []Option) (*client, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", email.ErrInvalidAccount)
	}
	if tokens == nil {
		return nil, fmt.Errorf("%w: no token source", email.ErrInvalidAccount)
	}
	// No timeout of the client: a request is bounded by its context, or by
	// requestTimeout when it has none (do), so a send may take the time
	// its tool gives it.
	c := &client{base: BaseURL, upload: UploadURL, http: &http.Client{}, tokens: email.OAuthTokens(tokens), now: time.Now, sleep: sleep}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// apiError is the error body of the API.
type apiError struct {
	Error struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

// statusError is an answer of the API other than 2xx.
type statusError struct {
	status int
	body   apiError
	// authenticate is the WWW-Authenticate header of the answer.
	authenticate string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("gmail: status %d (%s)", e.status, e.body.Error.Status)
}

// request is one call of the API.
type request struct {
	method string
	path   string
	query  url.Values
	body   []byte
	// upload: the path is under the upload URL, not the base URL.
	upload bool
	// contentType is the body's media type; empty: application/json.
	contentType string
}

// do sends the request with a fresh access token and decodes the JSON
// answer into out. wrote, when set, is called once the request is written.
func (c *client) do(ctx context.Context, r request, out any, wrote func()) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}
	tok, err := c.tokens.Token(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	base := c.base
	if r.upload {
		base = c.upload
	}
	u := base + "/" + r.path
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(traced(ctx, wrote), r.method, u, body)
	if err != nil {
		return fmt.Errorf("gmail: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Accept", "application/json")
	if r.body != nil {
		contentType := r.contentType
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		se := &statusError{status: resp.StatusCode, authenticate: resp.Header.Get("WWW-Authenticate")}
		_ = json.Unmarshal(data, &se.body) // best effort: the status is what counts
		return se
	}
	if err != nil {
		return transportError(ctx, err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("gmail: unreadable answer: %w", err)
	}
	return nil
}

// readError classifies a failed read: a refused token or scope is an
// authentication failure, a missing message is not found, a busy or failing
// API is unreachable.
func readError(err error) error {
	var se *statusError
	if !errors.As(err, &se) {
		return err
	}
	switch {
	case se.status == http.StatusUnauthorized, se.status == http.StatusForbidden:
		return fmt.Errorf("%w: %w", email.ErrAuthFailed, err)
	case se.status == http.StatusNotFound:
		return fmt.Errorf("%w: %w", email.ErrMessageNotFound, err)
	case se.status == http.StatusTooManyRequests, se.status >= http.StatusInternalServerError:
		return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
	}
	return err
}

// transportError classifies a request that got no answer.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("gmail: %w", ctx.Err())
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	if errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &verify) {
		return fmt.Errorf("%w: %w", email.ErrTLS, err)
	}
	return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
}

// profile is GET profile: the signed-in address.
type profile struct {
	EmailAddress string `json:"emailAddress"`
}

func (c *client) profile(ctx context.Context) (profile, error) {
	var p profile
	if err := c.do(ctx, request{method: http.MethodGet, path: "profile"}, &p, nil); err != nil {
		return profile{}, readError(err)
	}
	return p, nil
}
