package ports

import (
	"context"
	"errors"
)

// WebFetch is the web page reading port (E9-7): an address gives back the
// page's main text, extracted on the machine, whatever the extractor behind
// it.
type WebFetch interface {
	Fetch(ctx context.Context, url string) (WebPage, error)
}

// WebPage is a page read from the web: its address after redirects, its
// title and its main text (no menus, banners or footers).
type WebPage struct {
	URL   string
	Title string
	Text  string
}

// Failures of a page read. Adapters wrap them; callers test them with
// errors.Is, never an adapter's own error.
var (
	// ErrWebFetchInvalidURL: the address is not an http(s) address with a
	// host; nothing was sent.
	ErrWebFetchInvalidURL = errors.New("web fetch: invalid url")
	// ErrWebFetchBlocked: the address, or one it redirects to, is on the
	// machine or its local network (loopback, private, link-local…).
	ErrWebFetchBlocked = errors.New("web fetch: blocked address")
	// ErrWebFetchNotPage: the response is not a web page (HTML or plain
	// text).
	ErrWebFetchNotPage = errors.New("web fetch: not a page")
	// ErrWebFetchTooLarge: the page is over the size the reader accepts.
	ErrWebFetchTooLarge = errors.New("web fetch: too large")
	// ErrWebFetchNoText: the page holds no readable text (a page built by
	// scripts, for one).
	ErrWebFetchNoText = errors.New("web fetch: no readable text")
	// ErrWebFetchUnavailable: the page cannot be read (non-2xx status, too
	// many redirects, network failure).
	ErrWebFetchUnavailable = errors.New("web fetch: unavailable")
)
