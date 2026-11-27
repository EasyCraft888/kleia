package carddav

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// wellKnown is the well-known URI of CardDAV (RFC 6764 § 5).
const wellKnown = "/.well-known/carddav"

// discover finds the address books of the server of u (RFC 6764 § 6): the
// current user's principal asked of u, then of /.well-known/carddav, then
// of the context URL of the host's SRV record; the principal's address
// book home set; its address books. Its requests follow the redirections
// (following), and each is sent to the host the previous one was answered
// by. It returns the client of the host the address books were found on:
// every path is absolute on it, and its root URL.
func discover(ctx context.Context, hc webdav.HTTPClient, u *url.URL, lookup Lookup) (*carddav.Client, string, []carddav.AddressBook, error) {
	host, home, err := homeSet(ctx, hc, u)
	if err != nil && !fatal(err) && lookup != nil {
		if found, lerr := lookup(ctx, u.Hostname()); lerr == nil && found != "" {
			srv, uerr := httpsURL(found)
			if uerr != nil {
				return nil, "", nil, uerr
			}
			host, home, err = homeSet(ctx, hc, srv)
		}
	}
	if err != nil {
		return nil, "", nil, discoveryError(err)
	}
	f := &following{next: hc}
	at, err := carddav.NewClient(f, "https://"+host)
	if err != nil {
		return nil, "", nil, fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, err)
	}
	books, err := at.FindAddressBooks(ctx, home)
	if err != nil && len(books) == 0 {
		return nil, "", nil, discoveryError(err)
	}
	root := "https://" + answered(f, host)
	c, err := carddav.NewClient(hc, root)
	if err != nil {
		return nil, "", nil, fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, err)
	}
	return c, root, books, nil
}

// answered is the host that answered f's last request, else host.
func answered(f *following, host string) string {
	if f.final != nil && f.final.Host != "" {
		return f.final.Host
	}
	return host
}

// homeSet is the host and the path of the current user's address book
// home set, its principal asked of u's path then of the well-known URI.
func homeSet(ctx context.Context, hc webdav.HTTPClient, u *url.URL) (string, string, error) {
	paths := []string{u.EscapedPath()}
	if paths[0] == "" {
		paths[0] = "/"
	}
	if paths[0] != wellKnown {
		paths = append(paths, wellKnown)
	}
	var last error
	for _, p := range paths {
		f := &following{next: hc}
		at, err := carddav.NewClient(f, "https://"+u.Host+p)
		if err != nil {
			return "", "", fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, err)
		}
		principal, err := at.FindCurrentUserPrincipal(ctx)
		if err == nil && principal != "" {
			// The principal is a path on the host that answered.
			host := answered(f, u.Host)
			f = &following{next: hc}
			c, cerr := carddav.NewClient(f, "https://"+host)
			if cerr != nil {
				return "", "", fmt.Errorf("%w: %w", contacts.ErrInvalidAccount, cerr)
			}
			home, herr := c.FindAddressBookHomeSet(ctx, principal)
			if herr == nil && home != "" {
				return answered(f, host), home, nil
			}
			err = herr
		}
		if fatal(err) {
			return "", "", err
		}
		last = err
	}
	if last == nil {
		last = errors.New("carddav: no address book home set")
	}
	return "", "", last
}

// fatal is a failure discovery does not go past: refused credentials, a
// connection that fails or is not secure, a cancelled call.
func fatal(err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, contacts.ErrAuthFailed), errors.Is(err, contacts.ErrTLS), errors.Is(err, contacts.ErrTLSRequired),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return true
	case errors.Is(err, contacts.ErrUnreachable):
		return status(err) == 0
	}
	return false
}

// discoveryError is the error of a discovery that found no address book:
// the fatal ones as they are, any other the server's answer that holds
// none.
func discoveryError(err error) error {
	if fatal(err) {
		return err
	}
	if strings.Contains(err.Error(), "unauthenticated") {
		return fmt.Errorf("%w: %w", contacts.ErrAuthFailed, err)
	}
	return fmt.Errorf("%w: no CardDAV address book found at this address: %w", contacts.ErrInvalidAccount, err)
}
