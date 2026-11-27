// Package oauth signs the accounts of an OAuth 2.0 provider in, and keeps
// their access tokens (ADR 0027). It is shared by the modules whose
// accounts sign in with such a provider (email, calendar: ADR 0080), each
// asking its own scopes and mapping the sentinels below to its own codes.
//
// The sign-in opens the provider's consent page in the system browser and
// waits for its redirection on a loopback listener, on a random port, with
// PKCE (S256) and a random state; the listener is closed as soon as the
// sign-in ends. The refresh token is a secret of the account: the settings
// store it in the keychain at Save, and Source reads it from there on every
// call. Access tokens and the scopes granted stay in memory, in a Cache
// keyed by the digest of the refresh token's reference and value. A
// refresh token the provider replaces is written back to the keychain,
// under the same reference: nothing else is ever written. No token is ever
// deleted on a failure, and none is logged.
package oauth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/ports"
)

// Errors of a sign-in and of a token source. Each module maps them to its
// own codes (email.*, calendar.*).
var (
	// ErrSignInDenied: the user refused the access.
	ErrSignInDenied = errors.New("oauth: the sign-in was refused")
	// ErrSignInTimeout: the sign-in did not complete in time.
	ErrSignInTimeout = errors.New("oauth: the sign-in did not complete in time")
	// ErrAuthFailed: the token endpoint refused the grant, or no refresh
	// token is stored.
	ErrAuthFailed = errors.New("oauth: authentication failed")
	// ErrUnreachable: the token endpoint failed or did not answer.
	ErrUnreachable = errors.New("oauth: the provider is unreachable")
	// ErrTLS: the token endpoint's certificate does not verify.
	ErrTLS = errors.New("oauth: secure connection failed")
	// ErrInvalidAccount: the account has no refresh token, no client, or no
	// secret store.
	ErrInvalidAccount = errors.New("oauth: invalid account")
)

// Provider is an OAuth 2.0 authorization server, as a desktop app reaches
// it: its endpoints, the scopes asked, the parameters added to the consent
// page, and the host of the loopback redirect.
type Provider struct {
	AuthURL, TokenURL string
	Scopes            []string
	// AuthParams are added to the consent page's URL.
	AuthParams map[string]string
	// RedirectHost is the host of the redirect URI: "127.0.0.1", or
	// "localhost", which also listens on [::1].
	RedirectHost string
	// Default is the client of an account that names none: Kleia's own
	// (ADR 0041); empty when the build carries none.
	Default Client
}

// Client is an OAuth 2.0 client: its ID, and its secret, empty for a
// public client.
type Client struct {
	ID, Secret string
}

// Google is Google's authorization server, asking for scopes, offline (a
// refresh token), with the consent page shown every time, so that a new
// sign-in always hands out a refresh token. builtin is the client of an
// account that names none (ADR 0041).
func Google(builtin Client, scopes ...string) Provider {
	return Provider{ //nolint:gosec // G101: public endpoints, no credential
		AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		Scopes:       slices.Clone(scopes),
		AuthParams:   map[string]string{"access_type": "offline", "prompt": "consent"},
		RedirectHost: "127.0.0.1",
		Default:      builtin,
	}
}

// Microsoft Graph scopes every module asks (E10-8): a refresh token and
// the profile. A token response may list scopes short, as asked, or fully
// qualified, under GraphResource: Token.Granted accepts both.
const (
	ScopeOfflineAccess = "offline_access"
	ScopeUserRead      = "User.Read"
)

// GraphResource prefixes a fully qualified Microsoft Graph scope.
const GraphResource = "https://graph.microsoft.com/"

// MicrosoftLogin is the Microsoft identity platform; the tenant follows it.
const MicrosoftLogin = "https://login.microsoftonline.com"

// DefaultTenant takes any work, school or personal Microsoft account.
const DefaultTenant = "common"

// tenantRe is the form of a tenant: a name, a domain or a GUID, starting
// with a letter or a digit, so never "." nor "..".
var tenantRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$`)

// ValidTenant tells whether tenant has the form of a Microsoft tenant.
func ValidTenant(tenant string) bool { return tenantRe.MatchString(tenant) }

// Microsoft is the Microsoft identity platform (v2.0) of a tenant
// (DefaultTenant when empty), asking for scopes, for a public client: no
// client secret, a loopback redirect to localhost. A tenant of another form
// gives a provider without endpoints, which every sign-in and refresh fails
// on: it never becomes a path of its own.
func Microsoft(tenant string, scopes ...string) Provider {
	if tenant == "" {
		tenant = DefaultTenant
	}
	base := MicrosoftLogin + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/"
	if !ValidTenant(tenant) {
		return Provider{Scopes: slices.Clone(scopes), RedirectHost: "localhost"}
	}
	return Provider{
		AuthURL:      base + "authorize",
		TokenURL:     base + "token",
		Scopes:       slices.Clone(scopes),
		RedirectHost: "localhost",
	}
}

// WithAuthParam is the provider with one more parameter on its consent
// page (login_hint…); p is left unchanged.
func (p Provider) WithAuthParam(key, value string) Provider {
	params := make(map[string]string, len(p.AuthParams)+1)
	maps.Copy(params, p.AuthParams)
	params[key] = value
	p.AuthParams = params
	return p
}

// Store is the keychain as this package uses it: it reads the refresh
// token and the client secret, and writes back a refresh token the provider
// replaced. The keychain adapter satisfies it.
type Store interface {
	Get(ctx context.Context, ref ports.SecretRef) (string, error)
	Set(ctx context.Context, ref ports.SecretRef, value string) error
}

// TokenTimeout bounds one call of the token endpoint: an exchange or a
// refresh.
const TokenTimeout = 30 * time.Second

// tokenTimeout is TokenTimeout, shortened by the tests.
var tokenTimeout = TokenTimeout

// tokenContext is ctx carrying the HTTP client of the token endpoint, with
// a bounded timeout, unless ctx already carries one.
func tokenContext(ctx context.Context) context.Context {
	if _, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok {
		return ctx
	}
	return context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: tokenTimeout})
}

// config is the oauth2 configuration of a provider for one client. The
// client authenticates in the form's parameters, as Google requires.
func (p Provider) config(clientID, clientSecret, redirect string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     oauth2.Endpoint{AuthURL: p.AuthURL, TokenURL: p.TokenURL, AuthStyle: oauth2.AuthStyleInParams},
		RedirectURL:  redirect,
		Scopes:       p.Scopes,
	}
}

// scopes are the scopes a token response granted, from its "scope" field.
func scopes(t *oauth2.Token) []string {
	s, _ := t.Extra("scope").(string)
	return strings.Fields(s)
}

// tokenError classifies a failure of the token endpoint: a refused grant or
// client is an authentication failure, a provider that fails or does not
// answer is unreachable, a certificate that does not verify is a TLS
// failure. A cancelled context stays as it is.
func tokenError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("oauth: %w", ctx.Err())
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		if re.Response != nil && (re.Response.StatusCode >= http.StatusInternalServerError || re.Response.StatusCode == http.StatusTooManyRequests) {
			return fmt.Errorf("%w: the token endpoint answered %d", ErrUnreachable, re.Response.StatusCode)
		}
		return fmt.Errorf("%w: the token endpoint refused the grant (%s)", ErrAuthFailed, safeCode(re.ErrorCode))
	}
	if tlsFailure(err) {
		return fmt.Errorf("%w: %w", ErrTLS, err)
	}
	var ne net.Error
	var ue *url.Error
	if errors.As(err, &ne) || errors.As(err, &ue) {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return fmt.Errorf("oauth: %w", err)
}

// safeCode keeps an OAuth error code when it is one (RFC 6749 §5.2: a short
// ASCII word), never text the provider made up.
func safeCode(code string) string {
	if code == "" || len(code) > 40 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return "no code"
	}
	return code
}

// tlsFailure tells whether err is a certificate that does not verify.
func tlsFailure(err error) bool {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	return errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &verify)
}
