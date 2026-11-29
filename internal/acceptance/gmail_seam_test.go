package acceptance_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/gmail"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// E10-7 seam: the only place the steps reach what E10-7 creates — the
// oauth package, the Gmail adapter and the email module's account
// connector. Before they exist, the bodies below return errGmailNotWired
// and the Gmail scenarios fail on it; the implementation replaces the
// bodies, and only them, with the wiring of cmd/assistant on the fakes:
//
//	withGmail: p := oauth.Google(oauth.Client{}); p.AuthURL, p.TokenURL = rig.authURL, rig.tokenURL
//	  (the same scopes and parameters as Google's, only the endpoints are the
//	  fake's); one oauth.NewCache() per world, kept in *rig.cache; then
//	  d.Open[email.KindGmail], d.OpenSender[email.KindGmail] and
//	  d.Connect[email.KindGmail] as cmd/assistant sets them, the adapter
//	  given gmail.WithBaseURL(rig.apiBase) and gmail.WithHTTPClient(rig.client),
//	  oauth.SignIn given rig.open as the browser, and the token store rig.store.
//	accountsCatalog.Connector: its result type becomes module.AccountConnector,
//	  its body email.NewAccountConnector(the world's deps) for email.ID.
//
// Nothing else in the steps names these packages.

// errGmailNotWired is the failure of every Gmail scenario until E10-7 wires
// the seam.
var errGmailNotWired = errors.New("E10-7: the gmail account kind is not wired in internal/acceptance/gmail_seam_test.go")

// gmailKind is the account kind of Gmail (email.KindGmail once it exists).
const gmailKind = "gmail"

// tokenStore is the keychain as the oauth package uses it: it reads the
// refresh token and writes back the one Google replaces (ADR 0027).
type tokenStore interface {
	Get(ctx context.Context, ref ports.SecretRef) (string, error)
	Set(ctx context.Context, ref ports.SecretRef, value string) error
}

// gmailRig is Google as the scenario fakes it, and what Kleia is given to
// reach it.
type gmailRig struct {
	authURL, tokenURL string       // the fake authorization server
	apiBase           string       // the fake Gmail API, …/gmail/v1/users/me
	client            *http.Client // trusts the fake Gmail API's certificate only
	store             tokenStore   // the system keychain
	open              func(url string) error
	// builtinClient and builtinSecret are Kleia's own Google client, as the
	// build links it in (ADR 0042): empty for a build without one.
	builtinClient, builtinSecret string
	// cache is the world's token cache (oauth.NewCache), created on first
	// use and kept for the whole scenario, as cmd/assistant keeps one.
	cache *any
}

// withGmail adds the gmail kind to the email module's dependencies, wired
// as cmd/assistant wires it, on the fakes.
func withGmail(d email.Deps, rig gmailRig) (email.Deps, error) {
	p := oauth.Google(oauth.Client{ID: rig.builtinClient, Secret: rig.builtinSecret}, gmail.Scopes...)
	p.AuthURL, p.TokenURL = rig.authURL, rig.tokenURL
	if *rig.cache == nil {
		*rig.cache = oauth.NewCache()
	}
	tokens, ok := (*rig.cache).(*oauth.Cache)
	if !ok {
		return d, errGmailNotWired
	}
	opts := []gmail.Option{
		gmail.WithBaseURL(rig.apiBase), gmail.WithHTTPClient(rig.client),
		// The multipart upload of messages/send (E46-1), under gmailUploadPrefix.
		gmail.WithUploadURL(strings.TrimSuffix(rig.apiBase, "/gmail/v1/users/me") + "/upload/gmail/v1/users/me"),
	}
	d.Open = maps.Clone(d.Open)
	d.OpenSender = maps.Clone(d.OpenSender)
	d.Connect = maps.Clone(d.Connect)
	d.Available = maps.Clone(d.Available)
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	// A build without Kleia's Google client does not offer Gmail (ADR 0042).
	d.Available[email.KindGmail] = func() bool { return p.Default.ID != "" }
	if d.Open == nil {
		d.Open = map[string]func(email.Account) (email.Mailbox, error){}
	}
	if d.OpenSender == nil {
		d.OpenSender = map[string]func(email.Account) (email.Sender, error){}
	}
	if d.Connect == nil {
		d.Connect = map[string]email.ConnectFunc{}
	}
	d.Open[email.KindGmail] = func(acc email.Account) (email.Mailbox, error) {
		src, err := mailSource(tokens, p, acc, rig.store)
		if err != nil {
			return nil, err
		}
		return gmail.New(acc, src, opts...)
	}
	d.OpenSender[email.KindGmail] = func(acc email.Account) (email.Sender, error) {
		src, err := mailSource(tokens, p, acc, rig.store)
		if err != nil {
			return nil, err
		}
		return gmail.NewSender(acc, src, opts...)
	}
	d.Connect[email.KindGmail] = gmail.Connect(p, rig.open, opts...)
	d.Check = maps.Clone(d.Check)
	if d.Check == nil {
		d.Check = map[string]email.CheckFunc{}
	}
	// The connection test, as cmd/assistant's checkGmail: a refresh token
	// replaced during the test is not written back.
	d.Check[email.KindGmail] = func(ctx context.Context, side string, acc email.Account, typed ports.Secrets) error {
		src, err := mailSource(tokens, p, acc, oauth.ReadOnly(typed))
		if err != nil {
			return err
		}
		if side == module.SideRead {
			mb, err := gmail.New(acc, src, opts...)
			if err != nil {
				return err
			}
			return mb.Check(ctx)
		}
		s, err := gmail.NewSender(acc, src, opts...)
		if err != nil {
			return err
		}
		return s.Check(ctx)
	}
	return d, nil
}

// mailSource is the token source of an OAuth email account, as
// cmd/assistant's mailTokens builds it: its failures carry the email
// sentinels.
func mailSource(tokens *oauth.Cache, p oauth.Provider, acc email.Account, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, email.ErrInvalidAccount
	}
	src, err := tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, store)
	return src, email.FromOAuth(err)
}

// Connector is the catalogue's account connector of a module (ADR 0028):
// nil for none.
func (c accountsCatalog) Connector(moduleID string) module.AccountConnector {
	if moduleID != email.ID {
		return nil
	}
	d, err := c.w.deps()
	if err != nil {
		return nil
	}
	return email.NewAccountConnector(d)
}
