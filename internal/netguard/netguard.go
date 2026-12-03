// Package netguard is the HTTP client of the requests Kleia sends where
// something else chose the address (a page the model reads, a page's
// brokered request, ADR 0088): it connects only to public addresses.
//
// A literal local host is refused before anything is sent (CheckURL), and
// the client of NewClient resolves a name itself, checks every address it
// resolves to, and dials the checked address, never the name again: DNS
// cannot point it to the machine or the local network, on the first
// request or on a redirect. It uses no proxy and keeps no cookie.
//
// Standard library only: the module and the adapter that use it map its
// errors to their own.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// MaxRedirects is the number of redirects the client follows.
const MaxRedirects = 5

// dialTimeout bounds the connection to a host.
const dialTimeout = 10 * time.Second

// ErrBlocked means the address is on the machine or a local network.
var ErrBlocked = errors.New("netguard: address not public")

// ErrInvalidURL means the address is not an http or https address with a
// host and no credentials.
var ErrInvalidURL = errors.New("netguard: invalid address")

// ErrTooManyRedirects means the response redirected more than MaxRedirects
// times.
var ErrTooManyRedirects = errors.New("netguard: too many redirects")

// Config sets the client up; a nil field takes its default.
type Config struct {
	// Lookup resolves a host name; nil: the system's resolver.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	// Dial connects to an address already checked ("ip:port"); nil: a
	// net.Dialer with a 10 s timeout.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// NewClient is an HTTP client that connects only to public addresses: no
// proxy, no cookie jar, at most MaxRedirects redirects, each to an address
// CheckURL accepts. It has no overall timeout: the caller bounds a request
// by its context or sets Timeout on the client.
func NewClient(config Config) *http.Client {
	lookup := config.Lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	dial := config.Dial
	if dial == nil {
		dialer := &net.Dialer{Timeout: dialTimeout}
		dial = dialer.DialContext
	}
	guarded := &guardedDialer{lookup: lookup, dial: dial}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            guarded.dialContext,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    dialTimeout,
			MaxResponseHeaderBytes: 64 << 10,
		},
		CheckRedirect: CheckRedirect,
	}
}

// CheckRedirect follows at most MaxRedirects redirects, each to an address
// CheckURL accepts: the client's redirect rule.
func CheckRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= MaxRedirects {
		return fmt.Errorf("%w: over %d", ErrTooManyRedirects, MaxRedirects)
	}
	return CheckURL(request.URL)
}

// CheckURL accepts an http or https address with a host and no
// credentials, whose host is not literally local (localhost, a loopback or
// private address...): ErrInvalidURL or ErrBlocked otherwise. A name is
// only checked once resolved, by the client.
func CheckURL(address *url.URL) error {
	scheme := strings.ToLower(address.Scheme)
	if (scheme != "http" && scheme != "https") || address.Hostname() == "" || address.User != nil {
		return ErrInvalidURL
	}
	host := strings.ToLower(strings.TrimSuffix(address.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("%w: %s", ErrBlocked, host)
	}
	if parsed, err := netip.ParseAddr(host); err == nil && Blocked(parsed) {
		return fmt.Errorf("%w: %s", ErrBlocked, host)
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

// Blocked tells whether an address is on the machine or a local network:
// loopback, private, link-local, multicast, unspecified, or one of
// nonPublic. An IPv4-mapped IPv6 address is judged as its IPv4 address.
func Blocked(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() {
		return true
	}
	for _, prefix := range nonPublic {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// guardedDialer resolves, checks, then dials the checked address.
type guardedDialer struct {
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	dial   func(ctx context.Context, network, address string) (net.Conn, error)
}

// dialContext connects to host:port only when every address the host
// resolves to is public, and dials those addresses, never the name: a
// resolution that mixes a public and a local address is refused whole.
func (guarded *guardedDialer) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrBlocked, address)
	}
	addresses, err := guarded.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, resolved := range addresses {
		connection, err := guarded.dial(ctx, network, net.JoinHostPort(resolved.Unmap().String(), port))
		if err == nil {
			return connection, nil
		}
		failures = append(failures, err)
	}
	return nil, fmt.Errorf("netguard: dial %s: %w", host, errors.Join(failures...))
}

// resolve is the addresses of host, each checked public.
func (guarded *guardedDialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		if Blocked(literal) {
			return nil, fmt.Errorf("%w: %s", ErrBlocked, host)
		}
		return []netip.Addr{literal}, nil
	}
	addresses, err := guarded.lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("netguard: resolve %s: %w", host, err)
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("netguard: resolve %s: no address", host)
	}
	for _, resolved := range addresses {
		if Blocked(resolved) {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlocked, host, resolved)
		}
	}
	return addresses, nil
}
