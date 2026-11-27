// Package google is the Google People API adapter of the
// contacts.ContactBook and contacts.ContactEditor ports, over People API
// v1 and net/http (ADR 0081).
//
// Every request carries an access token of the contacts account's own
// refresh token: the Gmail account's is never used. The contacts read are
// "My contacts" (people/me/connections), never "Other contacts" nor the
// directory; the groups are the contact groups of the user
// (USER_CONTACT_GROUP), their id the contactGroupId. A contact's opaque id
// is its resource name, people/c… (EncodeID, version 1). An update reads
// the contact, refuses it when its etag is not the version given
// (contacts.ErrContactChanged), and sends updateContact with that etag
// and the person fields it changes (updatePersonFields): Google refuses a
// stale etag too. Contact contents are never logged.
package google

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/conthttp"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// BaseURL is the People API v1.
const BaseURL = "https://people.googleapis.com/v1"

// UserInfoURL is Google's OpenID user info: the address signed in.
const UserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"

// The scopes (ADR 0081): "My contacts" and their groups, read and
// written; and the address of the account, which the connect step checks
// against the Gmail account's. Nothing of Gmail nor of the calendar.
const (
	ScopeContacts = "https://www.googleapis.com/auth/contacts"
	ScopeEmail    = "https://www.googleapis.com/auth/userinfo.email"
)

// Scopes are the scopes a google contacts account signs in with.
var Scopes = []string{ScopeContacts, ScopeEmail}

// idVersion is the version byte of the adapter's contact ids.
const idVersion = 1

// pageSize is the page of one connections request (Google's maximum).
const pageSize = 1000

// personFields are the fields read of a person.
const personFields = "names,nicknames,organizations,emailAddresses,phoneNumbers,addresses,birthdays,urls,biographies,memberships,metadata"

// Option configures the adapter (tests only).
type Option func(*options)

type options struct {
	base, userInfo string
	http           *http.Client
}

// WithBaseURL sets the API's base URL, …/v1.
func WithBaseURL(u string) Option { return func(o *options) { o.base = u } }

// WithUserInfoURL sets the user info's URL.
func WithUserInfoURL(u string) Option { return func(o *options) { o.userInfo = u } }

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(o *options) { o.http = h } }

// Adapter is the contacts of one google account: a contacts.ContactBook
// and a contacts.ContactEditor.
type Adapter struct {
	c, info *restapi.Client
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
	o := options{base: BaseURL, userInfo: UserInfoURL}
	for _, opt := range opts {
		opt(&o)
	}
	a := &Adapter{c: conthttp.New("google", o.base, tokens), info: conthttp.New("google", o.userInfo, tokens)}
	if o.http != nil {
		a.c.HTTP, a.info.HTTP = o.http, o.http
	}
	return a, nil
}

// contactGroup is a contact group of the user.
type contactGroup struct {
	ResourceName  string `json:"resourceName"`
	Name          string `json:"name"`
	FormattedName string `json:"formattedName"`
	GroupType     string `json:"groupType"`
}

// Groups implements contacts.ContactBook: the user's own groups, not the
// system ones (My contacts, Starred…).
func (a *Adapter) Groups(ctx context.Context) ([]contacts.Group, error) {
	var out []contacts.Group
	q := url.Values{"pageSize": {"1000"}, "groupFields": {"name,groupType"}}
	for range contacts.MaxRead / pageSize {
		var resp struct {
			ContactGroups []contactGroup `json:"contactGroups"`
			NextPageToken string         `json:"nextPageToken"`
		}
		if err := a.c.Do(ctx, restapi.Request{Method: http.MethodGet, Path: "contactGroups", Query: q}, &resp); err != nil {
			return nil, err //nolint:wrapcheck // classified by conthttp
		}
		for _, g := range resp.ContactGroups {
			if g.GroupType != "USER_CONTACT_GROUP" {
				continue
			}
			name := g.FormattedName
			if name == "" {
				name = g.Name
			}
			out = append(out, contacts.Group{ID: strings.TrimPrefix(g.ResourceName, "contactGroups/"), Name: name})
		}
		if resp.NextPageToken == "" {
			break
		}
		q.Set("pageToken", resp.NextPageToken)
	}
	return out, nil
}

// List implements contacts.ContactBook: every connection read, at most
// contacts.MaxRead, then selected (contacts.Select). Google's
// searchContacts needs a warm-up and matches prefixes only: the text is
// matched here, as for every other source.
func (a *Adapter) List(ctx context.Context, q contacts.Query) (contacts.Page, error) {
	var all []contacts.Contact
	capped := false
	params := url.Values{"personFields": {personFields}, "pageSize": {fmt.Sprint(pageSize)}}
	for page := 0; ; page++ {
		if page == contacts.MaxRead/pageSize {
			capped = true
			break
		}
		var resp struct {
			Connections   []person `json:"connections"`
			NextPageToken string   `json:"nextPageToken"`
		}
		if err := a.c.Do(ctx, restapi.Request{Method: http.MethodGet, Path: "people/me/connections", Query: params}, &resp); err != nil {
			return contacts.Page{}, err //nolint:wrapcheck // classified by conthttp
		}
		for _, p := range resp.Connections {
			c, err := p.contact()
			if err != nil {
				continue // a resource name too long to be an id
			}
			all = append(all, c)
		}
		if resp.NextPageToken == "" {
			break
		}
		params.Set("pageToken", resp.NextPageToken)
	}
	return contacts.Select(all, q, capped), nil
}

// contactName is the resource name of a contact: people/c and digits
// (never people/me, the user's own profile).
var contactName = regexp.MustCompile(`^people/c[0-9]+$`)

// decode reads an id of the adapter: a resource name people/c….
func decode(id contacts.ContactID) (string, error) {
	parts, err := contacts.DecodeID(id, idVersion, 1)
	if err != nil {
		return "", err //nolint:wrapcheck // the port's sentinel
	}
	name := parts[0]
	if !contactName.MatchString(name) {
		return "", contacts.ErrContactNotFound
	}
	return name, nil
}

// get reads the person of a resource name.
func (a *Adapter) get(ctx context.Context, name string) (person, error) {
	p, _, err := a.getRaw(ctx, name)
	return p, err
}

// getRaw reads the person of a resource name, and its JSON as read.
func (a *Adapter) getRaw(ctx context.Context, name string) (person, []byte, error) {
	var raw json.RawMessage
	q := url.Values{"personFields": {personFields}}
	if err := a.c.Do(ctx, restapi.Request{Method: http.MethodGet, Path: name, Query: q}, &raw); err != nil {
		return person{}, nil, err //nolint:wrapcheck // classified by conthttp
	}
	var p person
	if err := json.Unmarshal(raw, &p); err != nil {
		return person{}, nil, fmt.Errorf("google: %w: %w", contacts.ErrUnreachable, err)
	}
	return p, raw, nil
}

// Get implements contacts.ContactBook.
func (a *Adapter) Get(ctx context.Context, id contacts.ContactID) (contacts.Contact, error) {
	name, err := decode(id)
	if err != nil {
		return contacts.Contact{}, err
	}
	p, err := a.get(ctx, name)
	if err != nil {
		return contacts.Contact{}, err
	}
	return p.contact()
}

// Create implements contacts.ContactEditor: the new contact goes to "My
// contacts".
func (a *Adapter) Create(ctx context.Context, d contacts.Draft) (contacts.ContactID, error) {
	body, _, err := personBody(d.Contact(), allFields)
	if err != nil {
		return "", err
	}
	var p person
	q := url.Values{"personFields": {"metadata"}}
	if err := a.c.Do(ctx, restapi.Request{Method: http.MethodPost, Path: "people:createContact", Query: q, Body: body}, &p); err != nil {
		return "", err //nolint:wrapcheck // classified by conthttp
	}
	return contacts.EncodeID(idVersion, p.ResourceName) //nolint:wrapcheck // the port's sentinel
}

// Update implements contacts.ContactEditor: one read, its etag checked
// against version, then updateContact with that etag and the fields p
// changes. Google replaces a person field whole: the fields of a group p
// leaves unset (the family name when p sets the given name) and the
// sub-fields Kleia does not model are sent as read (updateBody).
func (a *Adapter) Update(ctx context.Context, id contacts.ContactID, p contacts.Patch, version string) error {
	name, err := decode(id)
	if err != nil {
		return err
	}
	if p.Empty() {
		return nil
	}
	current, raw, err := a.getRaw(ctx, name)
	if err != nil {
		return err
	}
	if version == "" || current.ETag != version {
		return fmt.Errorf("google: %w", contacts.ErrContactChanged)
	}
	body, fields, err := updateBody(raw, current, p)
	if err != nil {
		return err
	}
	q := url.Values{"updatePersonFields": {strings.Join(fields, ",")}, "personFields": {"metadata"}}
	return a.c.Do(ctx, restapi.Request{Method: http.MethodPatch, Path: name + ":updateContact", Query: q, Body: body}, nil) //nolint:wrapcheck // classified by conthttp
}

// address reads the address signed in.
func (a *Adapter) address(ctx context.Context) (string, error) {
	var info struct {
		Email string `json:"email"`
	}
	if err := a.info.Do(ctx, restapi.Request{Method: http.MethodGet}, &info); err != nil {
		return "", err //nolint:wrapcheck // classified by conthttp
	}
	return info.Email, nil
}
