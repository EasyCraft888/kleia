// Package restapi is the JSON REST client the adapters of an OAuth
// provider share, whatever their module (calendar/google, calendar/graph,
// contacts/google, contacts/graph): a fresh access token on every request,
// a bounded answer, and the failures handed to the module's own sentinels
// (Errors). Contents and the API's texts are never logged.
package restapi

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

// Errors are the sentinels of the module a client serves.
type Errors struct {
	// Token gives a failure of the token source (the oauth sentinels) the
	// module's sentinel; nil keeps it as it is.
	Token func(error) error
	// Status classifies an answer other than 2xx; nil keeps the
	// *StatusError.
	Status func(*StatusError) error
	// Unreachable wraps a request with no answer, an unreadable answer and
	// a next link outside the API; TLS a failed secure connection; Invalid
	// a body that does not marshal.
	Unreachable, TLS, Invalid error
}

// Client is a provider's API for one account.
type Client struct {
	Base   string
	HTTP   *http.Client
	Tokens Tokens
	// Headers are sent with every request (Graph's Prefer).
	Headers http.Header
	// Name prefixes the errors ("google", "graph").
	Name string
	// Errors are the module's sentinels.
	Errors Errors
}

// New is a client of base, with the default HTTP client.
func New(name, base string, tokens Tokens, errs Errors) *Client {
	return &Client{Base: base, HTTP: &http.Client{Timeout: RequestTimeout}, Tokens: tokens, Name: name, Errors: errs}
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

// apiError reads the error code of Google's and Graph's error bodies: a
// reason of the older Google APIs, Graph's code, the reason of Google's
// error details, else Google's status.
type apiError struct {
	Error struct {
		Code   json.RawMessage `json:"code"`
		Status string          `json:"status"`
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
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
	for _, d := range a.Error.Details {
		if d.Reason != "" {
			return d.Reason
		}
	}
	return a.Error.Status
}

// wrap is err wrapped in the sentinel s, when the module gives one.
func wrap(s, err error) error {
	if s == nil {
		return err
	}
	return fmt.Errorf("%w: %w", s, err)
}

var (
	errOutside    = errors.New("a link outside the API")
	errUnreadable = errors.New("unreadable answer")
)

// Do sends r with a fresh access token and decodes the JSON answer into
// out (nil: none read). A failure carries the module's sentinels (Errors).
func (c *Client) Do(ctx context.Context, r Request, out any) error {
	tok, err := c.Tokens.Token(ctx)
	if err != nil {
		if c.Errors.Token != nil {
			return c.Errors.Token(err)
		}
		return err //nolint:wrapcheck // the oauth sentinels
	}
	u := r.Path
	if r.Path == "" {
		u = c.Base
	} else if !strings.HasPrefix(r.Path, "https://") && !strings.HasPrefix(r.Path, "http://") {
		u = c.Base + "/" + r.Path // relative, a ":" of Google's custom methods included
	} else if parsed, err := url.Parse(r.Path); err != nil || !underBase(parsed, c.Base) {
		return fmt.Errorf("%s: %w", c.Name, wrap(c.Errors.Unreachable, errOutside))
	}
	if len(r.Query) > 0 {
		u += "?" + encode(r.Query)
	}
	var body io.Reader
	if r.Body != nil {
		data, err := json.Marshal(r.Body)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, wrap(c.Errors.Invalid, err))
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
		if c.Errors.Status == nil {
			return fmt.Errorf("%s: %w", c.Name, se)
		}
		return fmt.Errorf("%s: %w", c.Name, c.Errors.Status(se))
	}
	if err != nil {
		return c.transportError(ctx, err)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", c.Name, wrap(c.Errors.Unreachable, fmt.Errorf("%w: %w", errUnreadable, err)))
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

// deniedReasons are the scope codes Graph also gives a write to a folder
// shared read-only.
var deniedReasons = map[string]bool{"ErrorAccessDenied": true, "AccessDenied": true}

// ScopeMissing tells whether a 403 is a token that lacks a scope. On a
// write, Graph's access denied is a read-only folder instead (the connect
// step checked the write scope was granted).
func ScopeMissing(se *StatusError) bool {
	return se.Status == http.StatusForbidden && scopeReasons[se.Code] && (!se.Write || !deniedReasons[se.Code])
}

// Busy tells whether an answer is a rate limit or a failing API: worth
// trying later.
func Busy(se *StatusError) bool {
	return se.Status == http.StatusTooManyRequests || se.Status >= http.StatusInternalServerError ||
		se.Status == http.StatusForbidden && (se.Code == "rateLimitExceeded" || se.Code == "userRateLimitExceeded")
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
		return fmt.Errorf("%s: %w", c.Name, wrap(c.Errors.TLS, err))
	}
	return fmt.Errorf("%s: %w", c.Name, wrap(c.Errors.Unreachable, err))
}
