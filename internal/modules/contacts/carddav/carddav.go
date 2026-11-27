// Package carddav is the CardDAV adapter of the contacts.ContactBook and
// contacts.ContactEditor ports (RFC 6352), over
// github.com/emersion/go-webdav and the vCard mapping of contacts/vcard
// (ADR 0081, § CardDAV and .vcf).
//
// The server is reached over HTTPS only: an http:// URL, or a redirection
// to one, is contacts.ErrTLSRequired, before anything is sent. A 301, 302
// or 303 to a request other than GET (which Go would resend as a GET) is
// followed by discovery only, with the same method and body; anywhere
// else it is an error, never a write that seems to succeed. The address
// books are found from any URL of the server (RFC 6764): the URL itself,
// then /.well-known/carddav, then the _carddavs._tcp SRV record of its
// host. An account is the one address book its connect step chose. The
// password lives in the keychain; it is read on every call.
//
// A contact's opaque id is its resource's href and its UID (EncodeID,
// version 1; the href again for a card without UID); its version is the
// resource's ETag, sent back as If-Match by every write: a contact changed
// since is contacts.ErrContactChanged, never overwritten. A new card is
// written in vCard 4.0 (If-None-Match: *); an updated one keeps its
// version and every property the patch does not name, its lines as the
// server holds them (vcard.Edit). Contact contents are
// never logged.
package carddav

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"
	"golang.org/x/net/publicsuffix"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/conthttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth/restapi"
	"github.com/easycraft/kleia/internal/ports"
)

// idVersion is the version byte of the adapter's contact ids.
const idVersion = 1

// MaxResponse bounds the body of one answer: the cards of an address book,
// or one card.
const MaxResponse = 64 << 20

// maxRedirects bounds the redirections of one request.
const maxRedirects = 10

// SecretPassword is the secret field of a carddav account.
const SecretPassword = "password"

// Lookup finds the context URL of a domain's CardDAV service from its DNS
// SRV and TXT records (RFC 6764 § 3).
type Lookup func(ctx context.Context, domain string) (string, error)

type options struct {
	http   *http.Client
	lookup Lookup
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

// WithNow sets the clock of REV.
func WithNow(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

func newOptions(opts []Option) options {
	o := options{
		http:   &http.Client{Timeout: restapi.RequestTimeout},
		lookup: carddav.DiscoverContextURL,
		now:    time.Now,
	}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// config is a carddav account's configuration.
type config struct {
	URL         string `json:"url"`
	Username    string `json:"username"`
	AddressBook string `json:"addressBook"`
}

func decodeConfig(raw json.RawMessage) (config, *url.URL, error) {
	var c config
	if err := json.Unmarshal(raw, &c); err != nil {
		return config{}, nil, fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, err)
	}
	u, err := httpsURL(c.URL)
	return c, u, err
}

// httpsURL is the server's URL: https only, with a host, no credentials.
func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: the server URL cannot be read", contacts.ErrInvalidAccount)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("carddav: %q: %w", u.Scheme, contacts.ErrTLSRequired)
	}
	if u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%w: the server URL has no host, or holds credentials", contacts.ErrInvalidAccount)
	}
	u.Scheme, u.Fragment, u.RawQuery = "https", "", ""
	return u, nil
}

// Check is the check of a carddav account at save (contacts.Deps.Check):
// its URL is https. It reaches no server.
func Check(_ context.Context, r contacts.ConnectRequest) error {
	_, _, err := decodeConfig(r.Config)
	return err
}

// Adapter is the address book of one carddav account: a
// contacts.ContactBook and a contacts.ContactEditor.
type Adapter struct {
	acc     contacts.Account
	cfg     config
	base    *url.URL
	secrets ports.Secrets
	o       options

	mu     sync.Mutex
	client *carddav.Client
	hc     webdav.HTTPClient
	root   string
	books  []carddav.AddressBook
}

var (
	_ contacts.ContactBook   = (*Adapter)(nil)
	_ contacts.ContactEditor = (*Adapter)(nil)
)

// New is the adapter of acc, its password read from secrets under the
// account's keychain reference.
func New(acc contacts.Account, secrets ports.Secrets, opts ...Option) (*Adapter, error) {
	cfg, u, err := decodeConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	return &Adapter{acc: acc, cfg: cfg, base: u, secrets: secrets, o: newOptions(opts)}, nil
}

// dial is the client of the server, signed in with the account's
// password, and the address books RFC 6764 discovery finds there; both
// are found once per adapter.
func (a *Adapter) dial(ctx context.Context) (*carddav.Client, []carddav.AddressBook, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client != nil {
		return a.client, a.books, nil
	}
	hc, err := a.httpClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	c, root, books, err := discover(ctx, hc, a.base, a.o.lookup)
	if err != nil {
		return nil, nil, err
	}
	a.client, a.hc, a.root, a.books = c, hc, root, books
	return c, books, nil
}

// book is the account's address book, as the server lists it: one the
// server no longer has is contacts.ErrInvalidAccount (connect again).
func (a *Adapter) book(ctx context.Context) (*carddav.Client, carddav.AddressBook, error) {
	c, books, err := a.dial(ctx)
	if err != nil {
		return nil, carddav.AddressBook{}, classify(err)
	}
	for _, b := range books {
		if samePath(b.Path, a.cfg.AddressBook) {
			return c, b, nil
		}
	}
	return nil, carddav.AddressBook{}, fmt.Errorf("%w: the server no longer has the address book of the account", contacts.ErrInvalidAccount)
}

// samePath tells whether two collection paths name the same collection,
// with or without their trailing slash.
func samePath(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

func (a *Adapter) httpClient(ctx context.Context) (webdav.HTTPClient, error) {
	if a.secrets == nil {
		return nil, fmt.Errorf("%w: no password", contacts.ErrAuthFailed)
	}
	password, err := a.secrets.Get(ctx, module.AccountSecretRef(contacts.ID, a.acc.ID, SecretPassword))
	if err != nil || password == "" {
		return nil, fmt.Errorf("%w: no password in the keychain", contacts.ErrAuthFailed)
	}
	h := *a.o.http
	h.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// On a 301, 302 or 303 Go would resend a PROPFIND or a PUT as a
		// GET, without its body: the answer is then the redirection
		// itself, never the GET's (a write never seems to succeed).
		// Discovery follows it with the same method (following).
		if req.Method != via[0].Method {
			return http.ErrUseLastResponse
		}
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("carddav: redirected to %s: %w", req.URL.Scheme, contacts.ErrTLSRequired)
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: too many redirections", contacts.ErrUnreachable)
		}
		return nil
	}
	return webdav.HTTPClientWithBasicAuth(httpsOnly{&h}, a.cfg.Username, password), nil
}

// httpsOnly sends a request only over HTTPS, bounds its answer, and turns
// a failure into its contacts sentinel: an answer other than 2xx is
// classified as conthttp classifies one, the *restapi.StatusError kept.
type httpsOnly struct{ c *http.Client }

func (h httpsOnly) Do(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, "https") {
		return nil, fmt.Errorf("carddav: %s: %w", req.URL.Scheme, contacts.ErrTLSRequired)
	}
	resp, err := h.c.Do(req) //nolint:gosec // G704: the server the user configured, https only, checked above
	if err != nil {
		return nil, transportError(req.Context(), err)
	}
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		err := fmt.Errorf("carddav: %w", conthttp.Classify(&restapi.StatusError{Status: resp.StatusCode}))
		if resp.StatusCode/100 == 3 {
			if to, lerr := resp.Location(); lerr == nil {
				return nil, &redirectError{to: to, err: err}
			}
		}
		return nil, err
	}
	resp.Body = bounded{io.LimitReader(resp.Body, MaxResponse), resp.Body}
	return weakETags(req.Context(), resp)
}

// redirectError is a redirection the client did not follow: a 301, 302
// or 303 to a request other than GET. Only discovery follows it.
type redirectError struct {
	to  *url.URL
	err error
}

func (e *redirectError) Error() string { return e.err.Error() }
func (e *redirectError) Unwrap() error { return e.err }

// following follows the redirections the client leaves (redirectError)
// with the same method and body, over HTTPS only, at most maxRedirects:
// discovery's, Nextcloud's /.well-known/carddav being a 301. final is the
// URL that answered its last request: another host after a cross-host
// redirection.
type following struct {
	next  webdav.HTTPClient
	final *url.URL
}

func (f *following) Do(req *http.Request) (*http.Response, error) {
	for hops := 0; ; hops++ {
		resp, err := f.next.Do(req)
		var r *redirectError
		if !errors.As(err, &r) {
			if err == nil {
				f.final = req.URL
				if resp.Request != nil && resp.Request.URL != nil {
					f.final = resp.Request.URL
				}
			}
			return resp, err //nolint:wrapcheck // the client's errors, already classified
		}
		if hops >= maxRedirects {
			return nil, fmt.Errorf("%w: too many redirections", contacts.ErrUnreachable)
		}
		if !strings.EqualFold(r.to.Scheme, "https") {
			return nil, fmt.Errorf("carddav: redirected to %s: %w", r.to.Scheme, contacts.ErrTLSRequired)
		}
		if !sameSite(req.URL.Hostname(), r.to.Hostname()) {
			// The password goes with every hop: never to another site.
			return nil, fmt.Errorf("%w: redirected to another site", contacts.ErrUnreachable)
		}
		next := req.Clone(req.Context())
		next.URL, next.Host = r.to, ""
		if req.GetBody != nil {
			body, berr := req.GetBody()
			if berr != nil {
				return nil, fmt.Errorf("carddav: %w: %w", contacts.ErrUnreachable, berr)
			}
			next.Body = body
		} else if req.Body != nil && req.Body != http.NoBody {
			return nil, err //nolint:wrapcheck // a body that cannot be sent again: the redirection, classified
		}
		req = next
	}
}

// sameSite tells whether two hosts share their registrable domain
// (contacts.icloud.com and p42-contacts.icloud.com do; a server and an
// attacker's host do not), so that discovery's redirections never carry
// the password to another site.
func sameSite(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	da, erra := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(a))
	db, errb := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(b))
	return erra == nil && errb == nil && da == db
}

// weakTag is a weak ETag in a getetag property: W/"…", which go-webdav
// cannot unquote. Its quotes may be written as entities.
var weakTag = regexp.MustCompile(`(<(?:[A-Za-z0-9_.-]+:)?getetag(?:\s[^>]*)?>)\s*W/(?:"|&quot;|&#34;)(.*?)(?:"|&quot;|&#34;)\s*<`)

// weakETags keeps the weak ETags of an answer as they are, W/ included,
// so that go-webdav reads them: the ETag header and the getetag
// properties of a multi-status are quoted once more. The version of a
// contact is then W/"…" from the listing and from a read alike, and
// match sends it back unquoted.
func weakETags(ctx context.Context, resp *http.Response) (*http.Response, error) {
	if tag := resp.Header.Get("ETag"); strings.HasPrefix(tag, "W/") {
		resp.Header.Set("ETag", strconv.Quote(tag))
	}
	if resp.StatusCode != http.StatusMultiStatus {
		return resp, nil
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, transportError(ctx, err)
	}
	if bytes.Contains(body, []byte("W/")) {
		body = weakTag.ReplaceAllFunc(body, func(m []byte) []byte {
			g := weakTag.FindSubmatch(m)
			var quoted bytes.Buffer
			_ = xml.EscapeText(&quoted, []byte(strconv.Quote(`W/"`+html.UnescapeString(string(g[2]))+`"`)))
			return append(append(append([]byte{}, g[1]...), quoted.Bytes()...), '<')
		})
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	return resp, nil
}

type bounded struct {
	io.Reader
	io.Closer
}

func transportError(ctx context.Context, err error) error {
	if errors.Is(err, contacts.ErrTLSRequired) || errors.Is(err, contacts.ErrUnreachable) {
		return err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("carddav: %w", ctx.Err())
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	if errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &verify) || errors.As(err, &record) {
		return fmt.Errorf("carddav: %w: %w", contacts.ErrTLS, err)
	}
	return fmt.Errorf("carddav: %w: %w", contacts.ErrUnreachable, err)
}

// status is the HTTP status of a classified answer, 0 for none.
func status(err error) int {
	var se *restapi.StatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

// classify gives an error of go-webdav its contacts sentinel: the
// transport's and the answers' already have one; anything else is an
// answer the adapter cannot read.
func classify(err error) error {
	if err == nil {
		return nil
	}
	for _, s := range []error{
		contacts.ErrTLSRequired, contacts.ErrTLS, contacts.ErrUnreachable, contacts.ErrAuthFailed,
		contacts.ErrReadOnly, contacts.ErrContactNotFound, contacts.ErrContactChanged, contacts.ErrInvalidContact,
		contacts.ErrInvalidAccount, contacts.ErrScopeMissing, context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, s) {
			return err
		}
	}
	return fmt.Errorf("carddav: %w: %w", contacts.ErrUnreachable, err)
}
