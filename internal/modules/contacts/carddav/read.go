package carddav

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	govcard "github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/vcard"
)

// read is the cards of the address book, at most contacts.MaxRead (capped
// tells there were more), with the properties the mapping reads only.
func (a *Adapter) read(ctx context.Context) ([]vcard.Entry, bool, error) {
	c, book, err := a.book(ctx)
	if err != nil {
		return nil, false, err
	}
	// An empty filter matches every card (RFC 6352 § 10.5): "allof", as
	// servers that read an empty "anyof" as matching none (go-webdav's)
	// agree.
	objs, err := c.QueryAddressBook(ctx, book.Path, &carddav.AddressBookQuery{
		DataRequest: carddav.AddressDataRequest{Props: vcard.Fields},
		FilterTest:  carddav.FilterAllOf,
		Limit:       contacts.MaxRead + 1,
	})
	if err != nil && len(objs) == 0 {
		return nil, false, classify(err)
	}
	// A card the server answered but go-webdav could not decode is left
	// out: err then names it, beside the others.
	capped := len(objs) > contacts.MaxRead
	if capped {
		objs = objs[:contacts.MaxRead]
	}
	out := make([]vcard.Entry, 0, len(objs))
	for _, obj := range objs {
		if e, ok := entry(obj); ok {
			out = append(out, e)
		}
	}
	return out, capped, nil
}

// entry is an address object as a card with its id and version; false for
// one whose id cannot be encoded.
func entry(obj carddav.AddressObject) (vcard.Entry, bool) {
	uid := vcard.UID(obj.Card)
	if uid == "" {
		uid = obj.Path
	}
	id, err := contacts.EncodeID(idVersion, obj.Path, uid)
	if err != nil {
		return vcard.Entry{}, false
	}
	return vcard.Entry{ID: id, Version: obj.ETag, Card: obj.Card}, true
}

// Groups implements contacts.ContactBook: the categories of the cards and
// the group cards of the address book.
func (a *Adapter) Groups(ctx context.Context) ([]contacts.Group, error) {
	entries, _, err := a.read(ctx)
	if err != nil {
		return nil, err
	}
	_, groups := vcard.Read(entries)
	return groups, nil
}

// List implements contacts.ContactBook: the address book listed, then
// filtered by contacts.Select.
func (a *Adapter) List(ctx context.Context, q contacts.Query) (contacts.Page, error) {
	entries, capped, err := a.read(ctx)
	if err != nil {
		return contacts.Page{}, err
	}
	people, _ := vcard.Read(entries)
	return contacts.Select(people, q, capped), nil
}

// ref is a contact id, decoded: an absolute path on the server, never a
// URL of another one, in the account's address book.
type ref struct {
	href, uid string
}

func (a *Adapter) decode(id contacts.ContactID) (ref, error) {
	parts, err := contacts.DecodeID(id, idVersion, 2)
	if err != nil {
		return ref{}, err //nolint:wrapcheck // the port's errors
	}
	href := parts[0]
	if !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") || strings.Contains(href, "://") || strings.Contains(href, "/../") ||
		!strings.HasPrefix(href, strings.TrimSuffix(a.cfg.AddressBook, "/")+"/") {
		return ref{}, contacts.ErrContactNotFound
	}
	return ref{href: href, uid: parts[1]}, nil
}

// object reads the resource of id, whole, and its text: the card it holds
// must be the contact's.
func (a *Adapter) object(ctx context.Context, id contacts.ContactID) (ref, *carddav.Client, carddav.AddressBook, *carddav.AddressObject, []byte, error) {
	r, err := a.decode(id)
	if err != nil {
		return ref{}, nil, carddav.AddressBook{}, nil, nil, err
	}
	c, book, err := a.book(ctx)
	if err != nil {
		return ref{}, nil, carddav.AddressBook{}, nil, nil, err
	}
	obj, raw, err := a.fetch(ctx, r.href)
	if err != nil {
		return ref{}, nil, carddav.AddressBook{}, nil, nil, err
	}
	uid := vcard.UID(obj.Card)
	// A card without UID is named by its href.
	sameCard := uid == r.uid || (uid == "" && r.uid == r.href)
	if obj.Card == nil || vcard.IsGroup(obj.Card) || !sameCard {
		return ref{}, nil, carddav.AddressBook{}, nil, nil, contacts.ErrContactNotFound
	}
	return r, c, book, obj, raw, nil
}

// Get implements contacts.ContactBook: the card read whole; its groups are
// its categories and the group cards of the address book that list it.
func (a *Adapter) Get(ctx context.Context, id contacts.ContactID) (contacts.Contact, error) {
	_, c, book, obj, _, err := a.object(ctx, id)
	if err != nil {
		return contacts.Contact{}, err
	}
	entries := []vcard.Entry{{ID: id, Version: obj.ETag, Card: obj.Card}}
	entries = append(entries, a.groupCards(ctx, c, book)...)
	people, _ := vcard.Read(entries)
	if len(people) != 1 {
		return contacts.Contact{}, contacts.ErrContactNotFound
	}
	return people[0], nil
}

// groupCards are the group cards of the address book, asked of the server
// by their kind; none when it cannot filter them (the contact's groups are
// then its categories only).
func (a *Adapter) groupCards(ctx context.Context, c *carddav.Client, book carddav.AddressBook) []vcard.Entry {
	match := []carddav.TextMatch{{Text: string(govcard.KindGroup), MatchType: carddav.MatchEquals}}
	objs, err := c.QueryAddressBook(ctx, book.Path, &carddav.AddressBookQuery{
		DataRequest: carddav.AddressDataRequest{Props: vcard.Fields},
		PropFilters: []carddav.PropFilter{
			{Name: govcard.FieldKind, TextMatches: match},
			{Name: "X-ADDRESSBOOKSERVER-KIND", TextMatches: match},
		},
		FilterTest: carddav.FilterAnyOf,
		Limit:      contacts.MaxRead,
	})
	if err != nil && len(objs) == 0 {
		return nil
	}
	var out []vcard.Entry
	for _, obj := range objs {
		if !vcard.IsGroup(obj.Card) {
			continue
		}
		if e, ok := entry(obj); ok {
			out = append(out, e)
		}
	}
	return out
}

// resolve is the URL of a path of the server.
func (a *Adapter) resolve(href string) (string, webdav.HTTPClient, error) {
	a.mu.Lock()
	hc, root := a.hc, a.root
	a.mu.Unlock()
	base, err := url.Parse(root + "/")
	if err != nil || hc == nil {
		return "", nil, fmt.Errorf("%w: the server is not reached yet", contacts.ErrUnreachable)
	}
	return base.ResolveReference(&url.URL{Path: href}).String(), hc, nil
}

// fetch is the resource at href, read whole: its card, its ETag (W/"…"
// for a weak one, see weakETags; empty when the server gives none) and its
// text, as the server holds it.
func (a *Adapter) fetch(ctx context.Context, href string) (*carddav.AddressObject, []byte, error) {
	u, hc, err := a.resolve(href)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("carddav: %w: %w", contacts.ErrContactNotFound, err)
	}
	req.Header.Set("Accept", govcard.MIMEType)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); !strings.EqualFold(mt, govcard.MIMEType) && !strings.EqualFold(mt, "text/x-vcard") {
		return nil, nil, fmt.Errorf("carddav: %w: the server answered %q, not a card", contacts.ErrUnreachable, mt)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, transportError(ctx, err)
	}
	card, err := govcard.NewDecoder(bytes.NewReader(raw)).Decode()
	if err != nil {
		return nil, nil, fmt.Errorf("carddav: %w: the card cannot be read: %w", contacts.ErrUnreachable, err)
	}
	return &carddav.AddressObject{Path: href, ETag: etag(resp.Header.Get("ETag")), Card: card}, raw, nil
}

// etag is the ETag of a header, unquoted; a weak one W/"…" (weakETags
// quoted it once more).
func etag(h string) string {
	h = strings.TrimSpace(h)
	if v, err := strconv.Unquote(h); err == nil {
		return v
	}
	return h
}
