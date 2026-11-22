// Package oauth signs the email accounts of an OAuth 2.0 provider in, and
// keeps their access tokens (ADR 0020). It is shared by the adapters of
// such providers (Gmail).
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
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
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
}

// Gmail scopes: reading, and sending (ADR 0020).
const (
	ScopeGmailRead = "https://www.googleapis.com/auth/gmail.readonly"
	ScopeGmailSend = "https://www.googleapis.com/auth/gmail.send"
)

// Google is Google's authorization server, asking for Gmail's reading and
// sending, offline (a refresh token), with the consent page shown every
// time, so that a new sign-in always hands out a refresh token.
func Google() Provider {
	return Provider{ //nolint:gosec // G101: public endpoints, no credential
		AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		Scopes:       []string{ScopeGmailRead, ScopeGmailSend},
		AuthParams:   map[string]string{"access_type": "offline", "prompt": "consent"},
		RedirectHost: "127.0.0.1",
	}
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
			return fmt.Errorf("%w: the token endpoint answered %d", email.ErrUnreachable, re.Response.StatusCode)
		}
		return fmt.Errorf("%w: the token endpoint refused the grant (%s)", email.ErrAuthFailed, safeCode(re.ErrorCode))
	}
	if tlsFailure(err) {
		return fmt.Errorf("%w: %w", email.ErrTLS, err)
	}
	var ne net.Error
	var ue *url.Error
	if errors.As(err, &ne) || errors.As(err, &ue) {
		return fmt.Errorf("%w: %w", email.ErrUnreachable, err)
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
