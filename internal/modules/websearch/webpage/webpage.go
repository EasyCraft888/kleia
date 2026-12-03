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
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/markusmobius/go-trafilatura"
	"golang.org/x/net/html/charset"

	"github.com/easycraft/kleia/internal/netguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Bounds of a page read.
const (
	// MaxBodyBytes is the largest response read.
	MaxBodyBytes = 5 << 20
	// MaxRedirects is the number of redirects followed.
	MaxRedirects = netguard.MaxRedirects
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

// NewClient is an HTTP client that connects only to public addresses
// (netguard): the address is checked once resolved, when the connection is
// made, so DNS cannot point it to the machine or the local network. It
// uses no proxy.
func NewClient(timeout time.Duration) *http.Client {
	client := netguard.NewClient(netguard.Config{})
	client.Timeout = timeout
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.ResponseHeaderTimeout = timeout
	}
	return client
}

// checkURL keeps http(s) addresses with a host and no credentials, and
// refuses a literal local host (netguard.CheckURL), as the port's errors.
func checkURL(u *url.URL) error {
	if err := netguard.CheckURL(u); err != nil {
		return sendError(err)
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
// refused address or redirect keeps its sentinel (netguard's mapped to the
// port's), anything else is unavailable.
func sendError(err error) error {
	for _, mapping := range []struct{ from, to error }{
		{netguard.ErrBlocked, ports.ErrWebFetchBlocked},
		{netguard.ErrInvalidURL, ports.ErrWebFetchInvalidURL},
		{ports.ErrWebFetchBlocked, ports.ErrWebFetchBlocked},
		{ports.ErrWebFetchInvalidURL, ports.ErrWebFetchInvalidURL},
		{ports.ErrWebFetchUnavailable, ports.ErrWebFetchUnavailable},
	} {
		if errors.Is(err, mapping.from) {
			return fmt.Errorf("webpage: %w", mapping.to)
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
