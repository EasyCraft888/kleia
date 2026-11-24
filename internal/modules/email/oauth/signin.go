package oauth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauthloopback"
)

// SignInTimeout bounds a sign-in: the user has this long to consent in the
// browser.
const SignInTimeout = oauthloopback.Timeout

// signInTimeout is SignInTimeout, shortened by the tests.
var signInTimeout = SignInTimeout

// Grant is what a sign-in obtained: the refresh token to store, the first
// access token and the scopes the user granted.
type Grant struct {
	RefreshToken, AccessToken string
	Expiry                    time.Time
	Scopes                    []string
}

// SignIn signs a client in with the provider: it listens on loopback,
// opens the consent page with open (the system browser), waits for the
// provider's redirection with the right state, then exchanges its code
// against the PKCE verifier. A request with another state is answered 400
// and the wait goes on. The listener is closed when SignIn returns. The
// user refusing is ErrSignInDenied, no answer within SignInTimeout
// ErrSignInTimeout, a cancelled ctx its error.
func SignIn(ctx context.Context, p Provider, clientID, clientSecret string, open func(string) error) (Grant, error) {
	l, err := oauthloopback.Listen(p.RedirectHost, 0)
	if err != nil {
		return Grant{}, err //nolint:wrapcheck // already says what failed
	}
	state, err := oauthloopback.NewState()
	if err != nil {
		l.Close()
		return Grant{}, err //nolint:wrapcheck // already says what failed
	}
	verifier := oauth2.GenerateVerifier()
	cfg := p.config(clientID, clientSecret, l.Redirect)
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	for k, v := range p.AuthParams {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	cb, err := l.Await(ctx, state, signInTimeout, func() error {
		if err := open(cfg.AuthCodeURL(state, opts...)); err != nil {
			return fmt.Errorf("oauth: open the browser: %w", err)
		}
		return nil
	})
	switch {
	case errors.Is(err, oauthloopback.ErrTimeout):
		return Grant{}, email.ErrSignInTimeout
	case err != nil:
		return Grant{}, err //nolint:wrapcheck // already says what failed
	}
	if cb.Error != "" || cb.Code == "" {
		return Grant{}, fmt.Errorf("%w (%s)", email.ErrSignInDenied, safeCode(cb.Error))
	}
	tok, err := cfg.Exchange(tokenContext(ctx), cb.Code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Grant{}, tokenError(ctx, err)
	}
	if tok.RefreshToken == "" {
		return Grant{}, fmt.Errorf("%w: no refresh token was handed out", email.ErrAuthFailed)
	}
	return Grant{RefreshToken: tok.RefreshToken, AccessToken: tok.AccessToken, Expiry: tok.Expiry, Scopes: scopes(tok)}, nil
}

// errNoRefreshToken: the keychain holds no refresh token for the account.
var errNoRefreshToken = errors.New("oauth: no refresh token stored")
