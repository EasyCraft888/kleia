package caldav

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	goical "github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

// wellKnown is the well-known URI of CalDAV (RFC 6764 § 5).
const wellKnown = "/.well-known/caldav"

// discover finds the calendars of the server of u (RFC 6764 § 6): the
// current user's principal asked of u, then of /.well-known/caldav, then of
// the context URL of the host's SRV record; the principal's calendar home
// set; its calendar collections that hold events. It returns the client of
// the host they were found on: every path is absolute on it.
func discover(ctx context.Context, hc webdav.HTTPClient, u *url.URL, lookup Lookup) (*caldav.Client, []caldav.Calendar, error) {
	c, home, err := homeSet(ctx, hc, u)
	if err != nil && !fatal(err) && lookup != nil {
		if found, lerr := lookup(ctx, u.Hostname()); lerr == nil && found != "" {
			srv, uerr := httpsURL(found)
			if uerr != nil {
				return nil, nil, uerr
			}
			if !pinned(u.Hostname(), srv.Hostname()) {
				// The DNS answer names another host: the password is not
				// sent there; the user gives the calendars' full URL.
				return nil, nil, fmt.Errorf("%w: the SRV record names the host %s", calendar.ErrDiscoveryFailed, srv.Hostname())
			}
			c, home, err = homeSet(ctx, hc, srv)
		}
	}
	if err != nil {
		return nil, nil, discoveryError(err)
	}
	all, err := c.FindCalendars(ctx, home)
	if err != nil && len(all) == 0 {
		return nil, nil, discoveryError(err)
	}
	out := make([]caldav.Calendar, 0, len(all))
	for _, cal := range all {
		if len(cal.SupportedComponentSet) == 0 || slices.Contains(cal.SupportedComponentSet, goical.CompEvent) {
			out = append(out, cal)
		}
	}
	return c, out, nil
}

// pinned tells whether the host target may be sent the credentials typed
// for the host typed: it is that host or one of its subdomains (an IP
// address only itself, and is reached only when typed). It is close to the rule Go follows to keep Authorization
// on a redirection.
func pinned(typed, target string) bool {
	typed, target = strings.ToLower(strings.TrimSuffix(typed, ".")), strings.ToLower(strings.TrimSuffix(target, "."))
	if typed == "" || target == "" {
		return false
	}
	if target == typed {
		return true
	}
	if net.ParseIP(typed) != nil || net.ParseIP(target) != nil {
		return false
	}
	return strings.HasSuffix(target, "."+typed)
}

// finalHost records the host the last answer came from, after its
// redirections.
type finalHost struct {
	hc   webdav.HTTPClient
	host string
}

func (f *finalHost) Do(req *http.Request) (*http.Response, error) {
	resp, err := f.hc.Do(req)
	if err == nil && resp.Request != nil && resp.Request.URL != nil {
		f.host = resp.Request.URL.Host
	}
	return resp, err //nolint:wrapcheck // the transport's errors, already classified
}

// homeSet is the calendar home set of the current user, asked of u's path
// then of the well-known URI, with the client of the host that answered:
// u's, or the one a redirection led to (which the transport pins to u's
// host or its subdomains).
func homeSet(ctx context.Context, hc webdav.HTTPClient, u *url.URL) (*caldav.Client, string, error) {
	root := "https://" + u.Host
	paths := []string{u.EscapedPath()}
	if paths[0] == "" {
		paths[0] = "/"
	}
	if paths[0] != wellKnown {
		paths = append(paths, wellKnown)
	}
	var last error
	for _, p := range paths {
		final := &finalHost{hc: hc, host: u.Host}
		at, err := caldav.NewClient(final, root+p)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", calendar.ErrInvalidAccount, err)
		}
		principal, err := at.FindCurrentUserPrincipal(ctx)
		if err == nil && principal != "" {
			c, cerr := caldav.NewClient(hc, "https://"+final.host)
			if cerr != nil {
				return nil, "", fmt.Errorf("%w: %w", calendar.ErrInvalidAccount, cerr)
			}
			home, herr := c.FindCalendarHomeSet(ctx, principal)
			if herr == nil && home != "" {
				return c, home, nil
			}
			err = herr
		}
		if fatal(err) {
			return nil, "", err
		}
		last = err
	}
	if last == nil {
		last = errors.New("caldav: no calendar home set")
	}
	return nil, "", last
}

// fatal is a failure discovery does not go past: refused credentials, a
// connection that fails or is not secure, a cancelled call.
func fatal(err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, calendar.ErrAuthFailed), errors.Is(err, calendar.ErrTLS), errors.Is(err, calendar.ErrTLSRequired),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return true
	case errors.Is(err, calendar.ErrUnreachable):
		return status(err) == 0
	}
	return false
}

// discoveryError is the error of a discovery that found no calendar: the
// fatal ones as they are, any other the server's answer that holds none.
func discoveryError(err error) error {
	if fatal(err) {
		return err
	}
	if strings.Contains(err.Error(), "unauthenticated") {
		return fmt.Errorf("%w: %w", calendar.ErrAuthFailed, err)
	}
	if errors.Is(err, calendar.ErrDiscoveryFailed) {
		return err
	}
	return fmt.Errorf("%w: %w", calendar.ErrDiscoveryFailed, err)
}
