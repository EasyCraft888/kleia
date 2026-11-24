// Package webpage implements the ports.WebFetch port: it downloads a page
// and extracts its main text on the machine with go-trafilatura (the Go
// port of Trafilatura), with no third-party reader service.
//
// The page is chosen by the model, so the reader refuses what is on the
// machine or its local network: a literal local host is refused before
// anything is sent, and the client of NewClient checks the address it
// actually connects to (after DNS, on every redirect), so a public name
// resolving to a private address is refused too. There is no proxy: the
// connection is to the page's host. Redirects are bounded, responses are
// bounded, and only HTML and plain text are read.
package webpage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/markusmobius/go-trafilatura"
	"golang.org/x/net/html/charset"

	"github.com/easycraft/kleia/internal/ports"
)

// Bounds of a page read.
const (
	// MaxBodyBytes is the largest response read.
	MaxBodyBytes = 5 << 20
	// MaxRedirects is the number of redirects followed.
	MaxRedirects = 5
	// dialTimeout bounds the connection to the page's host.
	dialTimeout = 10 * time.Second
)

// accept is the Accept header: the page types the reader extracts.
const accept = "text/html,application/xhtml+xml,text/plain;q=0.9"

// userAgent names a generic client, never the user.
const userAgent = "Mozilla/5.0 (compatible; Kleia page reader)"

// Config sets the adapter up.
type Config struct {
	// HTTPClient sends the requests; nil: NewClient(30s). Its CheckRedirect
	// is replaced by the reader's.
	HTTPClient *http.Client
}

// Adapter is the page reader.
type Adapter struct {
	client *http.Client
}

// New creates the reader.
func New(cfg Config) *Adapter {
	client := cfg.HTTPClient
	if client == nil {
		client = NewClient(30 * time.Second)
	}
	c := *client
	c.CheckRedirect = checkRedirect
	return &Adapter{client: &c}
}

// NewClient is an HTTP client that connects only to public addresses: the
// address is checked once resolved, when the connection is made, so DNS
// cannot point it to the machine or the local network. It uses no proxy.
func NewClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: dialTimeout, Control: dialControl}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            dialer.DialContext,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    dialTimeout,
			ResponseHeaderTimeout:  timeout,
			MaxResponseHeaderBytes: 64 << 10,
		},
	}
}

// dialControl refuses a connection to an address that is not public.
func dialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ports.ErrWebFetchBlocked, address)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || blockedAddr(addr) {
		return fmt.Errorf("%w: %s", ports.ErrWebFetchBlocked, host)
	}
	return nil
}

// nonPublic are the IPv4 ranges netip does not class as non-global but that
// are not the public internet: "this network", shared address space
// (carrier-grade NAT) and benchmarking.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("198.18.0.0/15"),
}

// blockedAddr tells whether an address is on the machine or a local
// network: loopback, private, link-local, multicast, unspecified, or one of
// nonPublic. An IPv4-mapped IPv6 address is judged as its IPv4 address.
func blockedAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return true
	}
	for _, p := range nonPublic {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// checkURL keeps http(s) addresses with a host and no credentials, without
// their fragment, and refuses a literal local host.
func checkURL(u *url.URL) error {
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("webpage: %w", ports.ErrWebFetchInvalidURL)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("webpage: %w: %s", ports.ErrWebFetchBlocked, host)
	}
	if addr, err := netip.ParseAddr(host); err == nil && blockedAddr(addr) {
		return fmt.Errorf("webpage: %w: %s", ports.ErrWebFetchBlocked, host)
	}
	return nil
}

// checkRedirect follows at most MaxRedirects redirects, each to an address
// checkURL accepts.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= MaxRedirects {
		return fmt.Errorf("webpage: %w: over %d redirects", ports.ErrWebFetchUnavailable, MaxRedirects)
	}
	return checkURL(req.URL)
}

// Fetch implements ports.WebFetch.
func (a *Adapter) Fetch(ctx context.Context, raw string) (ports.WebPage, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchInvalidURL)
	}
	if err := checkURL(u); err != nil {
		return ports.WebPage{}, err
	}
	u.Fragment = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchInvalidURL)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", userAgent)
	resp, err := a.client.Do(req)
	if err != nil {
		return ports.WebPage{}, sendError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ports.WebPage{}, fmt.Errorf("webpage: %w (HTTP %d)", ports.ErrWebFetchUnavailable, resp.StatusCode)
	}
	if resp.ContentLength > MaxBodyBytes {
		return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchTooLarge)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		return ports.WebPage{}, fmt.Errorf("webpage: %w: %w", ports.ErrWebFetchUnavailable, err)
	}
	if len(body) > MaxBodyBytes {
		return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchTooLarge)
	}
	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL
	}
	return extract(final, resp.Header.Get("Content-Type"), body)
}

// sendError is the port failure of a request that got no response: a
// refused address or redirect keeps its sentinel, anything else is
// unavailable.
func sendError(err error) error {
	for _, sentinel := range []error{ports.ErrWebFetchBlocked, ports.ErrWebFetchInvalidURL, ports.ErrWebFetchUnavailable} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("webpage: %w", sentinel)
		}
	}
	return fmt.Errorf("webpage: %w: %w", ports.ErrWebFetchUnavailable, err)
}

// extract reads the page's main text: as it is for plain text, through
// trafilatura for HTML. The body is converted to UTF-8 first.
func extract(final *url.URL, contentType string, body []byte) (ports.WebPage, error) {
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ports.WebPage{}, fmt.Errorf("webpage: %w: %q", ports.ErrWebFetchNotPage, contentType)
	}
	utf8, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		utf8 = bytes.NewReader(body)
	}
	page := ports.WebPage{URL: final.String()}
	switch media {
	case "text/plain":
		text, err := io.ReadAll(utf8)
		if err != nil {
			return ports.WebPage{}, fmt.Errorf("webpage: %w: %w", ports.ErrWebFetchUnavailable, err)
		}
		page.Text = strings.TrimSpace(string(text))
	case "text/html", "application/xhtml+xml":
		res, err := trafilatura.Extract(utf8, trafilatura.Options{
			OriginalURL: final, EnableFallback: true, ExcludeComments: true,
		})
		if err != nil || res == nil {
			return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchNoText)
		}
		page.Title = strings.TrimSpace(res.Metadata.Title)
		page.Text = strings.TrimSpace(res.ContentText)
	default:
		return ports.WebPage{}, fmt.Errorf("webpage: %w: %s", ports.ErrWebFetchNotPage, media)
	}
	// A page built by scripts has no body text: the fallback extractor then
	// gives back its title alone.
	if page.Text == "" || page.Text == page.Title {
		return ports.WebPage{}, fmt.Errorf("webpage: %w", ports.ErrWebFetchNoText)
	}
	return page, nil
}
