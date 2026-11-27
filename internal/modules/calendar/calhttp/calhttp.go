// Package calhttp is the JSON REST client the calendar adapters of an
// OAuth provider share (calendar/google, calendar/graph): a fresh access
// token on every request, a bounded answer, and the failures classified
// into the calendar sentinels. Event contents and the API's texts are
// never logged.
package calhttp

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
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/oauth"
)

// Tokens hands out an account's access tokens (*oauth.Source).
type Tokens interface {
	Token(ctx context.Context) (oauth.Token, error)
}

// Granted hands out the access token of a sign-in, before the account is
// saved.
type Granted struct{ Tok oauth.Token }

// Token implements Tokens.
func (g Granted) Token(context.Context) (oauth.Token, error) { return g.Tok, nil }

// MaxResponse bounds the body of one answer.
const MaxResponse = 8 << 20

// RequestTimeout bounds one request.
const RequestTimeout = 60 * time.Second

// Client is a provider's API for one account.
type Client struct {
	Base   string
	HTTP   *http.Client
	Tokens Tokens
	// Headers are sent with every request (Graph's Prefer).
	Headers http.Header
	// Name prefixes the errors ("google", "graph").
	Name string
}

// New is a client of base, with the default HTTP client.
func New(name, base string, tokens Tokens) *Client {
	return &Client{Base: base, HTTP: &http.Client{Timeout: RequestTimeout}, Tokens: tokens, Name: name}
}

// Request is one call of the API.
type Request struct {
	Method string
	// Path is relative to Base, already escaped; or an absolute URL under
	// Base (a next page link).
	Path  string
	Query url.Values
	// Body is marshalled to JSON when set.
	Body any
	// IfMatch is sent as If-Match when set.
	IfMatch string
}

// StatusError is an answer other than 2xx.
type StatusError struct {
	Status int
	// Code is the provider's error code or reason, when it gives one.
	Code string
	// Write tells the request was a write (any method but GET).
	Write bool
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("status %d (%s)", e.Status, e.Code)
}

// apiError reads the error code of Google's and Graph's error bodies.
type apiError struct {
	Error struct {
		Code   json.RawMessage `json:"code"`
		Status string          `json:"status"`
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
	} `json:"error"`
}

func (a apiError) code() string {
	if len(a.Error.Errors) > 0 && a.Error.Errors[0].Reason != "" {
		return a.Error.Errors[0].Reason
	}
	var s string
	if json.Unmarshal(a.Error.Code, &s) == nil && s != "" {
		return s
	}
	return a.Error.Status
}

// Do sends r with a fresh access token and decodes the JSON answer into
// out (nil: none read). A failure is classified (Classify).
func (c *Client) Do(ctx context.Context, r Request, out any) error {
	tok, err := c.Tokens.Token(ctx)
	if err != nil {
		return calendar.FromOAuth(err) //nolint:wrapcheck // the calendar sentinels, wrapping oauth's
	}
	u := r.Path
	if r.Path == "" {
		u = c.Base
	} else if parsed, err := url.Parse(r.Path); err != nil || !parsed.IsAbs() {
		u = c.Base + "/" + r.Path
	} else if !underBase(parsed, c.Base) {
		return fmt.Errorf("%s: %w: a link outside the API", c.Name, calendar.ErrUnreachable)
	}
	if len(r.Query) > 0 {
		u += "?" + encode(r.Query)
	}
	var body io.Reader
	if r.Body != nil {
		data, err := json.Marshal(r.Body)
		if err != nil {
			return fmt.Errorf("%s: %w: %w", c.Name, calendar.ErrInvalidEvent, err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
	if err != nil {
		return fmt.Errorf("%s: request: %w", c.Name, err)
	}
	for k, v := range c.Headers {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Accept", "application/json")
	if r.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.IfMatch != "" {
		req.Header.Set("If-Match", r.IfMatch)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return c.transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponse))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		se := &StatusError{Status: resp.StatusCode, Write: r.Method != http.MethodGet}
		var a apiError
		if json.Unmarshal(data, &a) == nil {
			se.Code = a.code()
		}
		return fmt.Errorf("%s: %w", c.Name, Classify(se))
	}
	if err != nil {
		return c.transportError(ctx, err)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w: unreadable answer: %w", c.Name, calendar.ErrUnreachable, err)
	}
	return nil
}

// encode is a query, its "$" kept (Graph's $select, $top…) and spaces as
// %20.
func encode(q url.Values) string {
	return strings.NewReplacer("%24", "$", "+", "%20").Replace(q.Encode())
}

// underBase tells whether a link is on the API's host, so that a next
// page never sends the token elsewhere.
func underBase(link *url.URL, base string) bool {
	b, err := url.Parse(base)
	return err == nil && link.Scheme == b.Scheme && link.Host == b.Host
}

// scopeReasons are the codes of a token that lacks a scope.
var scopeReasons = map[string]bool{
	"insufficientPermissions": true, "ACCESS_TOKEN_SCOPE_INSUFFICIENT": true,
	"ErrorAccessDenied": true, "AccessDenied": true, "Authorization_RequestDenied": true,
}

// deniedReasons are the scope codes Graph also gives a write to a calendar
// shared read-only: on a write, they are ErrReadOnly (the connect step
// checked the write scope was granted).
var deniedReasons = map[string]bool{"ErrorAccessDenied": true, "AccessDenied": true}

// Classify gives a failed answer its calendar sentinel: a refused token is
// ErrAuthFailed, a missing scope ErrScopeMissing (an access denied on a
// write ErrReadOnly), any other refusal
// ErrReadOnly, a missing event ErrEventNotFound, a failed If-Match
// ErrEventChanged, a refused body ErrInvalidEvent, a busy or failing API
// ErrUnreachable.
func Classify(se *StatusError) error {
	switch {
	case se.Status == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", calendar.ErrAuthFailed, se)
	case se.Status == http.StatusForbidden && scopeReasons[se.Code] && (!se.Write || !deniedReasons[se.Code]):
		return fmt.Errorf("%w: %w", calendar.ErrScopeMissing, se)
	case se.Status == http.StatusTooManyRequests, se.Status >= http.StatusInternalServerError,
		se.Status == http.StatusForbidden && (se.Code == "rateLimitExceeded" || se.Code == "userRateLimitExceeded"):
		return fmt.Errorf("%w: %w", calendar.ErrUnreachable, se)
	case se.Status == http.StatusForbidden:
		return fmt.Errorf("%w: %w", calendar.ErrReadOnly, se)
	case se.Status == http.StatusNotFound, se.Status == http.StatusGone:
		return fmt.Errorf("%w: %w", calendar.ErrEventNotFound, se)
	case se.Status == http.StatusPreconditionFailed, se.Status == http.StatusConflict:
		return fmt.Errorf("%w: %w", calendar.ErrEventChanged, se)
	case se.Status == http.StatusBadRequest:
		return fmt.Errorf("%w: %w", calendar.ErrInvalidEvent, se)
	}
	return se
}

// ConnectError is a failed call of a connect step, after the sign-in: a
// refused token, a missing scope, a failed secure connection, an
// unreachable provider and a cancelled context stay as they are; any other
// answer (a 404, a 403 refusal, a 400…) is ErrUnreachable, never the code
// of an event.
func ConnectError(err error) error {
	for _, keep := range []error{
		calendar.ErrAuthFailed, calendar.ErrScopeMissing, calendar.ErrTLS, calendar.ErrUnreachable,
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, keep) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", calendar.ErrUnreachable, err) //nolint:errorlint // the event's sentinel is dropped
}

// transportError classifies a request that got no answer.
func (c *Client) transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", c.Name, ctx.Err())
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	if errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &verify) {
		return fmt.Errorf("%s: %w: %w", c.Name, calendar.ErrTLS, err)
	}
	return fmt.Errorf("%s: %w: %w", c.Name, calendar.ErrUnreachable, err)
}
