package acceptance_test

import (
	"errors"
	"maps"
	"net/http"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/outlook"
	"github.com/easycraft/kleia/internal/oauth"
)

// E10-8 seam: the only place the steps reach what E10-8 creates — the
// Microsoft provider of the oauth package and the Outlook adapter. Before
// they exist, withOutlook returns errOutlookNotWired and the Outlook
// scenarios fail on it; the implementation replaces its body, and only it,
// with the wiring of cmd/assistant on the fakes:
//
//	provider: tenant → oauth.Microsoft(tenant), its AuthURL and TokenURL
//	  rebased from https://login.microsoftonline.com onto rig.loginBase (the
//	  tenant and the /oauth2/v2.0/… paths kept: the fake checks them; the
//	  scopes, the parameters and RedirectHost are Microsoft's);
//	the token cache: the world's, in *rig.cache, created with
//	  oauth.NewCache() if the Gmail wiring has not already (one per world,
//	  as cmd/assistant keeps one);
//	d.Open[email.KindOutlook], d.OpenSender[email.KindOutlook]: the token
//	  source of the provider of acc.OAuth.Tenant ("common" when empty) and
//	  of acc.OAuth.ClientID, the refresh token read from rig.store, then
//	  outlook.New / outlook.NewSender(acc, src, opts...), the adapter given
//	  outlook.WithBaseURL(rig.graphBase) and outlook.WithHTTPClient(rig.client);
//	d.Connect[email.KindOutlook]: the outlook connect step on the same
//	  provider and options, oauth.SignIn given rig.open as the browser and no
//	  client secret.
//
// Nothing else in the steps names these packages.

// errOutlookNotWired is the failure of every Outlook scenario until E10-8
// wires the seam.
var errOutlookNotWired = errors.New("E10-8: the outlook account kind is not wired in internal/acceptance/outlook_seam_test.go")

// outlookKind is the account kind of Outlook (email.KindOutlook once it
// exists).
const outlookKind = "outlook"

// outlookRig is Microsoft as the scenario fakes it, and what Kleia is given
// to reach it.
type outlookRig struct {
	loginBase string       // the fake identity platform, in place of https://login.microsoftonline.com
	graphBase string       // the fake Graph, …/v1.0/me
	client    *http.Client // trusts the fake Graph's certificate only
	store     tokenStore   // the system keychain
	open      func(url string) error
	// cache is the world's token cache (oauth.NewCache), shared with the
	// gmail kind, created on first use and kept for the whole scenario.
	cache *any
}

// withOutlook adds the outlook kind to the email module's dependencies,
// wired as cmd/assistant wires it, on the fakes.
func withOutlook(d email.Deps, rig outlookRig) (email.Deps, error) {
	if rig.loginBase == "" || rig.graphBase == "" || rig.client == nil || rig.store == nil || rig.open == nil || rig.cache == nil {
		return d, errors.New("the Outlook rig is incomplete")
	}
	provider := func(tenant string) oauth.Provider {
		p := oauth.Microsoft(tenant, outlook.Scopes...)
		p.AuthURL = rig.loginBase + strings.TrimPrefix(p.AuthURL, oauth.MicrosoftLogin)
		p.TokenURL = rig.loginBase + strings.TrimPrefix(p.TokenURL, oauth.MicrosoftLogin)
		return p
	}
	if *rig.cache == nil {
		*rig.cache = oauth.NewCache()
	}
	tokens, ok := (*rig.cache).(*oauth.Cache)
	if !ok {
		return d, errOutlookNotWired
	}
	opts := []outlook.Option{outlook.WithBaseURL(rig.graphBase), outlook.WithHTTPClient(rig.client)}
	d.Open = maps.Clone(d.Open)
	d.OpenSender = maps.Clone(d.OpenSender)
	d.Connect = maps.Clone(d.Connect)
	if d.Open == nil {
		d.Open = map[string]func(email.Account) (email.Mailbox, error){}
	}
	if d.OpenSender == nil {
		d.OpenSender = map[string]func(email.Account) (email.Sender, error){}
	}
	if d.Connect == nil {
		d.Connect = map[string]email.ConnectFunc{}
	}
	d.Open[email.KindOutlook] = func(acc email.Account) (email.Mailbox, error) {
		src, err := mailSource(tokens, provider(acc.OAuth.Tenant), acc, rig.store)
		if err != nil {
			return nil, err
		}
		return outlook.New(acc, src, opts...)
	}
	d.OpenSender[email.KindOutlook] = func(acc email.Account) (email.Sender, error) {
		src, err := mailSource(tokens, provider(acc.OAuth.Tenant), acc, rig.store)
		if err != nil {
			return nil, err
		}
		return outlook.NewSender(acc, src, opts...)
	}
	d.Connect[email.KindOutlook] = outlook.Connect(provider, rig.open, opts...)
	return d, nil
}
