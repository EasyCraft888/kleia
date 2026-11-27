// Package graph is the Microsoft Graph adapter of the contacts.ContactBook
// and contacts.ContactEditor ports, over Graph v1.0 and net/http (ADR
// 0081).
//
// Every request carries an access token of the contacts account's own
// refresh token, on the Outlook account's client and tenant: the Outlook
// account's token is never used. Every request asks for immutable ids
// (Prefer: IdType="ImmutableId"). The groups are the contact folders under
// the default one; a contact of the default folder is in no group. A
// contact's opaque id is its ImmutableId (EncodeID, version 1), its
// version its changeKey. An update reads the contact, refuses it when its
// changeKey is not the version given (contacts.ErrContactChanged), then
// writes with If-Match on the etag read. HTML notes become text. Contact
// contents are never logged.
package graph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/conthttp"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// BaseURL is Microsoft Graph of the signed-in user.
const BaseURL = "https://graph.microsoft.com/v1.0/me"

// ScopeContacts is the contacts scope (ADR 0081): the contacts of every
// folder of the user, read and written.
const ScopeContacts = "Contacts.ReadWrite"

// Scopes are the scopes a microsoft contacts account signs in with: a
// refresh token, the profile, the contacts. Nothing of the mail nor of the
// calendar.
var Scopes = []string{oauth.ScopeOfflineAccess, oauth.ScopeUserRead, ScopeContacts}

// idVersion is the version byte of the adapter's contact ids.
const idVersion = 1

// pageSize is the page of one request.
const pageSize = 100

// preferImmutableID is sent with every request.
const preferImmutableID = `IdType="ImmutableId"`

// contactFields are the fields read of a contact.
const contactFields = "id,changeKey,displayName,givenName,surname,nickName,companyName,jobTitle,emailAddresses," +
	"businessPhones,homePhones,mobilePhone,homeAddress,businessAddress,otherAddress,birthday,businessHomePage," +
	"personalNotes,parentFolderId"

// Option configures the adapter (tests only).
type Option func(*restapi.Client)

// WithBaseURL sets Graph's base URL, …/v1.0/me.
func WithBaseURL(u string) Option { return func(c *restapi.Client) { c.Base = u } }

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) Option {
	return func(c *restapi.Client) {
		if h != nil {
			c.HTTP = h
		}
	}
}

// Adapter is the contacts of one microsoft account: a
// contacts.ContactBook and a contacts.ContactEditor.
type Adapter struct {
	c *restapi.Client
}

var (
	_ contacts.ContactBook   = (*Adapter)(nil)
	_ contacts.ContactEditor = (*Adapter)(nil)
)

// New is the adapter of acc, its access tokens from tokens.
func New(acc contacts.Account, tokens restapi.Tokens, opts ...Option) (*Adapter, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", contacts.ErrInvalidAccount)
	}
	return newAdapter(tokens, opts)
}

func newAdapter(tokens restapi.Tokens, opts []Option) (*Adapter, error) {
	if tokens == nil {
		return nil, fmt.Errorf("%w: no token source", contacts.ErrInvalidAccount)
	}
	c := conthttp.New("graph", BaseURL, tokens)
	c.Headers = http.Header{"Prefer": {preferImmutableID}}
	for _, opt := range opts {
		opt(c)
	}
	return &Adapter{c: c}, nil
}

// page is a page of a Graph collection.
type page[T any] struct {
	Value    []T    `json:"value"`
	NextLink string `json:"@odata.nextLink"`
}

// each reads the pages of a collection until stop, or until it has read
// limit values: capped then tells there were more.
func each[T any](ctx context.Context, c *restapi.Client, path string, q url.Values, limit int, visit func(T)) (capped bool, err error) {
	r := restapi.Request{Method: http.MethodGet, Path: path, Query: q}
	n := 0
	for {
		var p page[T]
		if err := c.Do(ctx, r, &p); err != nil {
			return false, err //nolint:wrapcheck // classified by conthttp
		}
		for _, v := range p.Value {
			if n == limit {
				return true, nil
			}
			visit(v)
			n++
		}
		if p.NextLink == "" {
			return false, nil
		}
		if n == limit {
			return true, nil
		}
		r = restapi.Request{Method: http.MethodGet, Path: p.NextLink}
	}
}

// folder is a contact folder of the user.
type folder struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Groups implements contacts.ContactBook: the contact folders under the
// default one.
func (a *Adapter) Groups(ctx context.Context) ([]contacts.Group, error) {
	var out []contacts.Group
	q := url.Values{"$select": {"id,displayName"}, "$top": {fmt.Sprint(pageSize)}}
	_, err := each(ctx, a.c, "contactFolders", q, contacts.MaxRead, func(f folder) {
		out = append(out, contacts.Group{ID: f.ID, Name: f.DisplayName})
	})
	return out, err
}

// List implements contacts.ContactBook: the contacts of the folder
// q.Group, or of the default folder and of every folder under it, at most
// contacts.MaxRead, then selected (contacts.Select). Graph's $search on
// contacts is partial: the text is matched here, as for every other
// source.
func (a *Adapter) List(ctx context.Context, q contacts.Query) (contacts.Page, error) {
	var all []contacts.Contact
	read := func(path, group string) (bool, error) {
		params := url.Values{"$select": {contactFields}, "$top": {fmt.Sprint(pageSize)}}
		return each(ctx, a.c, path, params, contacts.MaxRead-len(all), func(e contact) {
			c, err := e.contact(group)
			if err == nil { // an id too long to be one is left out
				all = append(all, c)
			}
		})
	}
	if q.Group != "" {
		capped, err := read("contactFolders/"+url.PathEscape(q.Group)+"/contacts", q.Group)
		if err != nil {
			return contacts.Page{}, err
		}
		return contacts.Select(all, q, capped), nil
	}
	folders, err := a.Groups(ctx)
	if err != nil {
		return contacts.Page{}, err
	}
	capped, err := read("contacts", "")
	for _, f := range folders {
		if err != nil || capped {
			break
		}
		capped, err = read("contactFolders/"+url.PathEscape(f.ID)+"/contacts", f.ID)
	}
	if err != nil {
		return contacts.Page{}, err
	}
	return contacts.Select(all, q, capped), nil
}

// decode reads an id of the adapter: an ImmutableId, never empty, "." nor
// "..", without "/" (a path segment of its own).
func decode(id contacts.ContactID) (string, error) {
	parts, err := contacts.DecodeID(id, idVersion, 1)
	if err != nil {
		return "", err //nolint:wrapcheck // the port's sentinel
	}
	raw := parts[0]
	if raw == "" || raw == "." || raw == ".." || strings.Contains(raw, "/") {
		return "", contacts.ErrContactNotFound
	}
	return raw, nil
}

// get reads a contact by its ImmutableId.
func (a *Adapter) get(ctx context.Context, id string) (contact, error) {
	var e contact
	q := url.Values{"$select": {contactFields}}
	err := a.c.Do(ctx, restapi.Request{Method: http.MethodGet, Path: "contacts/" + url.PathEscape(id), Query: q}, &e)
	return e, err //nolint:wrapcheck // classified by conthttp
}

// Get implements contacts.ContactBook. Its group is its folder, when it is
// one of the folders under the default one.
func (a *Adapter) Get(ctx context.Context, id contacts.ContactID) (contacts.Contact, error) {
	raw, err := decode(id)
	if err != nil {
		return contacts.Contact{}, err
	}
	e, err := a.get(ctx, raw)
	if err != nil {
		return contacts.Contact{}, err
	}
	folders, err := a.Groups(ctx)
	if err != nil {
		return contacts.Contact{}, err
	}
	group := ""
	for _, f := range folders {
		if f.ID == e.ParentFolderID {
			group = f.ID
		}
	}
	return e.contact(group)
}

// Create implements contacts.ContactEditor: the new contact goes to the
// default folder.
func (a *Adapter) Create(ctx context.Context, d contacts.Draft) (contacts.ContactID, error) {
	body, err := contactBody(d.Contact(), allFields)
	if err != nil {
		return "", err
	}
	var e contact
	if err := a.c.Do(ctx, restapi.Request{Method: http.MethodPost, Path: "contacts", Body: body}, &e); err != nil {
		return "", err //nolint:wrapcheck // classified by conthttp
	}
	return contacts.EncodeID(idVersion, e.ID) //nolint:wrapcheck // the port's sentinel
}

// Update implements contacts.ContactEditor: one read, its changeKey
// checked against version, then the fields p changes, with If-Match on
// the etag read.
func (a *Adapter) Update(ctx context.Context, id contacts.ContactID, p contacts.Patch, version string) error {
	raw, err := decode(id)
	if err != nil {
		return err
	}
	if p.Empty() {
		return nil
	}
	current, err := a.get(ctx, raw)
	if err != nil {
		return err
	}
	if version == "" || current.ChangeKey != version {
		return fmt.Errorf("graph: %w", contacts.ErrContactChanged)
	}
	c, err := current.contact("")
	if err != nil {
		return err
	}
	body, err := contactBody(renamed(c, p), patchFields(p))
	if err != nil {
		return err
	}
	return a.c.Do(ctx, restapi.Request{ //nolint:wrapcheck // classified by conthttp
		Method: http.MethodPatch, Path: "contacts/" + url.PathEscape(raw), Body: body, IfMatch: current.ETag,
	}, nil)
}

// profile is GET /me: the signed-in address.
type profile struct {
	Mail              string `json:"mail"`
	UserPrincipalName string `json:"userPrincipalName"`
}

func (a *Adapter) profile(ctx context.Context) (profile, error) {
	var p profile
	err := a.c.Do(ctx, restapi.Request{Method: http.MethodGet, Query: url.Values{"$select": {"mail,userPrincipalName"}}}, &p)
	return p, err //nolint:wrapcheck // classified by conthttp
}

// sameAddress compares two addresses, ignoring case.
func sameAddress(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
