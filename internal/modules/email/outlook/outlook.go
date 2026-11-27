// Package outlook is the Outlook adapter of the email.Mailbox and
// email.Sender ports, over Microsoft Graph v1.0 and net/http (ADR 0027).
//
// Every request carries an access token from the account's oauth.Source,
// and asks Graph for immutable ids (Prefer: IdType="ImmutableId"), so that a
// message keeps its id when it is moved; the adapter never sees the refresh
// token. It only looks: it never PATCHes a message (no read mark), never
// moves nor deletes one, and never downloads an attachment, which it
// describes from its metadata. A message is read as HTML (Prefer:
// outlook.body-content-type="html"): Graph turns a plain-text body into
// HTML, so the text is derived from it with email.HTMLText.
//
// Graph searches with KQL ($search), ranks its matches by relevance, cannot
// sort them nor search by read state: the adapter asks for the 100 first
// matches, sorts them newest first itself, and keeps the unread ones for an
// unread-only search, which reaches only the 100 most recent matches; a
// search therefore reaches only 100 matches, and the adapter says so
// whenever Graph gave all 100 (email.LimitedSearch).
//
// Sending posts the message rendered by email/compose to sendMail as MIME,
// the only form that keeps In-Reply-To and References, once: it is never
// retried. The MIME given is the copy with its Bcc header: Graph takes the
// recipients from the headers and Exchange removes Bcc before delivery.
// Exchange files what it sends in Sent Items itself. The Message-ID
// returned is the one composed. Subjects, bodies and Graph's texts are
// never logged.
package outlook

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
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
)

// BaseURL is Microsoft Graph for the signed-in user.
const BaseURL = "https://graph.microsoft.com/v1.0/me"

// maxResponse bounds the body of one answer of Graph: a message holds its
// HTML body, never its attachments.
const maxResponse = 16 * email.MaxPartBytes

// requestTimeout bounds one request when the caller's context has no
// deadline.
const requestTimeout = 60 * time.Second

// Preferences sent to Graph.
const (
	preferImmutableID = `IdType="ImmutableId"`
	preferHTML        = `outlook.body-content-type="html"`
)

// messageIDRe is the form of a Graph message (or folder) id.
var messageIDRe = regexp.MustCompile(`^[A-Za-z0-9=_-]{1,512}$`)

// Microsoft Graph's mail scopes (E10-8): reading and sending.
const (
	ScopeMailRead = "Mail.Read"
	ScopeMailSend = "Mail.Send"
)

// Scopes are the scopes an Outlook account signs in with: a refresh token,
// the profile, reading and sending.
var Scopes = []string{oauth.ScopeOfflineAccess, oauth.ScopeUserRead, ScopeMailRead, ScopeMailSend}

// Tokens hands out the account's access tokens (*oauth.Source).
type Tokens interface {
	Token(ctx context.Context) (oauth.Token, error)
}

// client is Microsoft Graph for one account.
type client struct {
	base   string
	http   *http.Client
	tokens Tokens
	now    func() time.Time
}

// Option configures the adapter (tests only).
type Option func(*client)

// WithBaseURL sets Graph's base URL, …/v1.0/me.
func WithBaseURL(u string) Option { return func(c *client) { c.base = u } }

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

func newClient(acc email.Account, tokens Tokens, opts []Option) (*client, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", email.ErrInvalidAccount)
	}
	if tokens == nil {
		return nil, fmt.Errorf("%w: no token source", email.ErrInvalidAccount)
	}
	c := &client{base: BaseURL, http: &http.Client{Timeout: requestTimeout}, tokens: email.OAuthTokens(tokens), now: time.Now}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// graphError is the error body of Graph.
type graphError struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// statusError is an answer of Graph other than 2xx.
type statusError struct {
	status int
	code   string
	// authenticate is the WWW-Authenticate header of the answer.
	authenticate string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("outlook: status %d (%s)", e.status, safeCode(e.code))
}

// safeCode keeps a Graph error code when it is one (a short ASCII word),
// never text Graph made up.
func safeCode(code string) string {
	if code == "" || len(code) > 64 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		return "no code"
	}
	return code
}

// request is one call of Graph. path is already escaped.
type request struct {
	method      string
	path        string
	query       url.Values
	body        []byte
	contentType string
	prefer      []string
	// link, when set, is the whole address to call, an @odata.nextLink of
	// Graph's own host (sameOrigin); path and query are then unused.
	link string
}

// encodeQuery writes the query as Graph reads it: the $ of the system
// options kept, spaces as %20, keys sorted.
func encodeQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		for _, v := range q[k] {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(strings.ReplaceAll(url.QueryEscape(k), "%24", "$"))
			b.WriteByte('=')
			b.WriteString(strings.ReplaceAll(url.QueryEscape(v), "+", "%20"))
		}
	}
	return b.String()
}

// do sends the request with a fresh access token, asking for immutable ids,
// and decodes the JSON answer into out. wrote, when set, is called once the
// request is written.
func (c *client) do(ctx context.Context, r request, out any, wrote func()) error {
	tok, err := c.tokens.Token(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	u := c.base
	if r.path != "" {
		u += "/" + r.path
	}
	if len(r.query) > 0 {
		u += "?" + encodeQuery(r.query)
	}
	if r.link != "" {
		u = r.link
	}
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(traced(ctx, wrote), r.method, u, body)
	if err != nil {
		return fmt.Errorf("outlook: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Prefer", strings.Join(append([]string{preferImmutableID}, r.prefer...), ", "))
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var ge graphError
		_ = json.Unmarshal(data, &ge) // best effort: the status is what counts
		return &statusError{status: resp.StatusCode, code: ge.Error.Code, authenticate: resp.Header.Get("WWW-Authenticate")}
	}
	if err != nil {
		return transportError(ctx, err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("outlook: unreadable answer: %w", err)
	}
	return nil
}

// readError classifies a failed read: a refused token or scope is an
// authentication failure, a busy or failing Graph is unreachable, and a 404
// is missing, the error of what the path names: ErrMessageNotFound on a
// message, the invalid mailbox on a folder, an authentication failure on
// the account itself (a mailbox Graph cannot reach,
// MailboxNotEnabledForRESTAPI).
func readError(err, missing error) error {
	var se *statusError
	if !errors.As(err, &se) {
		return err
	}
	switch {
	case se.status == http.StatusUnauthorized, se.status == http.StatusForbidden:
		return fmt.Errorf("%w: %w", email.ErrAuthFailed, err)
	case se.status == http.StatusNotFound:
		return fmt.Errorf("%w: %w", missing, err)
	case se.status == http.StatusTooManyRequests, se.status >= http.StatusInternalServerError:
		return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
	}
	return err
}

// transportError classifies a request that got no answer.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("outlook: %w", ctx.Err())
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

// profile is GET /me: the signed-in address.
type profile struct {
	Mail              string `json:"mail"`
	UserPrincipalName string `json:"userPrincipalName"`
}

func (c *client) profile(ctx context.Context) (profile, error) {
	var p profile
	q := url.Values{"$select": {"mail,userPrincipalName"}}
	if err := c.do(ctx, request{method: http.MethodGet, path: "", query: q}, &p, nil); err != nil {
		return profile{}, readError(err, email.ErrAuthFailed)
	}
	return p, nil
}
