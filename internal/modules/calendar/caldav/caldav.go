// Package caldav is the CalDAV adapter of the calendar.Calendar and
// calendar.Editor ports (RFC 4791), over github.com/emersion/go-webdav
// (ADR 0080, § CalDAV and .ics).
//
// The server is reached over HTTPS only: an http:// URL, or a redirection
// to one, is calendar.ErrTLSRequired, before anything is sent. The
// calendars are found from any URL of the server (RFC 6764): the URL
// itself, then /.well-known/caldav, then the _caldavs._tcp SRV record of
// its host, then the URL as a calendar collection. The password lives in
// the keychain; it is read on every call.
//
// Reads query a time range and expand recurring events locally with
// calendar/ical: the CalDAV <C:expand> request is not used. An event's
// opaque id is its resource's href, its UID and its RECURRENCE-ID (empty
// for a series or a single event; EncodeID, version 1); its version is the
// resource's ETag, sent back as If-Match by every write. Writing an
// occurrence adds or rewrites its RECURRENCE-ID override; deleting one adds
// an EXDATE; writing the series rewrites its master VEVENT. Event contents
// are never logged.
package caldav

import (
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
	"sync"
	"time"

	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calhttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// idVersion is the version byte of the adapter's event ids.
const idVersion = 1

// MaxResponse bounds the body of one answer: a calendar's events of a
// window, or one resource.
const MaxResponse = 32 << 20

// maxRedirects bounds the redirections of one request.
const maxRedirects = 10

// SecretPassword is the secret field of a caldav account.
const SecretPassword = "password"

// Lookup finds the context URL of a domain's CalDAV service from its DNS
// SRV and TXT records (RFC 6764 § 3).
type Lookup func(ctx context.Context, domain string) (string, error)

type options struct {
	http   *http.Client
	lookup Lookup
	zone   *time.Location
	now    func() time.Time
}

// Option configures the adapter.
type Option func(*options)

// WithHTTPClient sets the HTTP client (tests: the httptest server's).
func WithHTTPClient(h *http.Client) Option {
	return func(o *options) {
		if h != nil {
			o.http = h
		}
	}
}

// WithLookup sets the SRV lookup of the discovery; nil turns it off.
func WithLookup(l Lookup) Option { return func(o *options) { o.lookup = l } }

// WithZone sets the zone floating times are read in: the user's.
func WithZone(z *time.Location) Option {
	return func(o *options) {
		if z != nil {
			o.zone = z
		}
	}
}

// WithNow sets the clock of DTSTAMP and LAST-MODIFIED.
func WithNow(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

func newOptions(opts []Option) options {
	o := options{
		http:   &http.Client{Timeout: calhttp.RequestTimeout},
		lookup: caldav.DiscoverContextURL,
		zone:   time.UTC,
		now:    time.Now,
	}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// config is a caldav account's configuration.
type config struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Calendar string `json:"calendar"`
}

func decodeConfig(raw json.RawMessage) (config, *url.URL, error) {
	var c config
	if err := json.Unmarshal(raw, &c); err != nil {
		return config{}, nil, fmt.Errorf("%w: %w", calendar.ErrInvalidAccount, err)
	}
	u, err := httpsURL(c.URL)
	return c, u, err
}

// httpsURL is the server's URL: https only, with a host, no credentials.
func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: the server URL cannot be read", calendar.ErrInvalidAccount)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("caldav: %q: %w", u.Scheme, calendar.ErrTLSRequired)
	}
	if u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%w: the server URL has no host, or holds credentials", calendar.ErrInvalidAccount)
	}
	u.Scheme, u.Fragment, u.RawQuery = "https", "", ""
	return u, nil
}

// Check is the check of a caldav account at save (calendar.Deps.Check): its
// URL is https. It reaches no server.
func Check(_ context.Context, r calendar.ConnectRequest) error {
	_, _, err := decodeConfig(r.Config)
	return err
}

// Adapter is the calendars of one caldav account: a calendar.Calendar and
// a calendar.Editor.
type Adapter struct {
	acc     calendar.Account
	cfg     config
	base    *url.URL
	secrets ports.Secrets
	o       options

	mu     sync.Mutex
	client *caldav.Client
	cals   []caldav.Calendar
}

var (
	_ calendar.Calendar = (*Adapter)(nil)
	_ calendar.Editor   = (*Adapter)(nil)
)

// New is the adapter of acc, its password read from secrets under the
// account's keychain reference.
func New(acc calendar.Account, secrets ports.Secrets, opts ...Option) (*Adapter, error) {
	cfg, u, err := decodeConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	return &Adapter{acc: acc, cfg: cfg, base: u, secrets: secrets, o: newOptions(opts)}, nil
}

// dial is the client of the server, signed in with the account's
// password, and the calendars RFC 6764 discovery finds there; both are
// found once per adapter.
func (a *Adapter) dial(ctx context.Context) (*caldav.Client, []caldav.Calendar, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client != nil {
		return a.client, a.cals, nil
	}
	hc, err := a.httpClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	c, cals, err := discover(ctx, hc, a.base, a.o.lookup)
	if err != nil {
		return nil, nil, err
	}
	a.client, a.cals = c, cals
	return c, cals, nil
}

func (a *Adapter) httpClient(ctx context.Context) (webdav.HTTPClient, error) {
	if a.secrets == nil {
		return nil, fmt.Errorf("%w: no password", calendar.ErrAuthFailed)
	}
	password, err := a.secrets.Get(ctx, module.AccountSecretRef(calendar.ID, a.acc.ID, SecretPassword))
	if err != nil || password == "" {
		return nil, fmt.Errorf("%w: no password in the keychain", calendar.ErrAuthFailed)
	}
	h := *a.o.http
	h.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("caldav: redirected to %s: %w", req.URL.Scheme, calendar.ErrTLSRequired)
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: too many redirections", calendar.ErrUnreachable)
		}
		if !pinned(via[0].URL.Hostname(), req.URL.Hostname()) {
			return fmt.Errorf("%w: redirected to the host %s", calendar.ErrDiscoveryFailed, req.URL.Hostname())
		}
		return nil
	}
	return webdav.HTTPClientWithBasicAuth(httpsOnly{&h}, a.cfg.Username, password), nil
}

// httpsOnly sends a request only over HTTPS, bounds its answer, and turns
// a failure into its calendar sentinel: an answer other than 2xx is
// classified as calhttp classifies one, the *calhttp.StatusError kept.
type httpsOnly struct{ c *http.Client }

func (h httpsOnly) Do(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, "https") {
		return nil, fmt.Errorf("caldav: %s: %w", req.URL.Scheme, calendar.ErrTLSRequired)
	}
	resp, err := h.c.Do(req) //nolint:gosec // G704: the server the user configured, https only, checked above
	if err != nil {
		return nil, transportError(req.Context(), err)
	}
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("caldav: %w", calhttp.Classify(&calhttp.StatusError{Status: resp.StatusCode}))
	}
	strongETag(resp.Header)
	resp.Body = bounded{io.LimitReader(resp.Body, MaxResponse), resp.Body}
	return resp, nil
}

// strongETag drops the W/ of a weak ETag header, which go-webdav cannot
// unquote: the resource is then read, and written back with If-Match of
// the strong form (a server that compares strictly answers 412, the event
// is reported changed, never overwritten). A weak ETag inside a
// multistatus body is not rewritten.
func strongETag(h http.Header) {
	if v := h.Get("ETag"); strings.HasPrefix(v, "W/") {
		h.Set("ETag", strings.TrimPrefix(v, "W/"))
	}
}

type bounded struct {
	io.Reader
	io.Closer
}

func transportError(ctx context.Context, err error) error {
	if errors.Is(err, calendar.ErrTLSRequired) || errors.Is(err, calendar.ErrUnreachable) || errors.Is(err, calendar.ErrDiscoveryFailed) {
		return err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("caldav: %w", ctx.Err())
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	if errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &verify) || errors.As(err, &record) {
		return fmt.Errorf("caldav: %w: %w", calendar.ErrTLS, err)
	}
	return fmt.Errorf("caldav: %w: %w", calendar.ErrUnreachable, err)
}

// status is the HTTP status of a classified answer, 0 for none.
func status(err error) int {
	var se *calhttp.StatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

// classify gives an error of go-webdav its calendar sentinel: the
// transport's and the answers' already have one; anything else is an
// answer the adapter cannot read.
func classify(err error) error {
	if err == nil {
		return nil
	}
	for _, s := range []error{
		calendar.ErrTLSRequired, calendar.ErrTLS, calendar.ErrUnreachable, calendar.ErrAuthFailed,
		calendar.ErrReadOnly, calendar.ErrEventNotFound, calendar.ErrEventChanged, calendar.ErrInvalidEvent,
		calendar.ErrInvalidAccount, calendar.ErrScopeMissing, context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, s) {
			return err
		}
	}
	return fmt.Errorf("caldav: %w: %w", calendar.ErrUnreachable, err)
}
