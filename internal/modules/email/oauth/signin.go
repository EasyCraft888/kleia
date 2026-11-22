package oauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/modules/email"
)

// SignInTimeout bounds a sign-in: the user has this long to consent in the
// browser.
const SignInTimeout = 5 * time.Minute

// signInTimeout is SignInTimeout, shortened by the tests.
var signInTimeout = SignInTimeout

// Grant is what a sign-in obtained: the refresh token to store, the first
// access token and the scopes the user granted.
type Grant struct {
	RefreshToken, AccessToken string
	Expiry                    time.Time
	Scopes                    []string
}

// callbackPage is what the browser shows once the provider redirected back
// to Kleia: no words, so nothing to translate (ADR 0020), whatever the
// outcome.
const callbackPage = `<!doctype html><html><head><meta charset="utf-8"><title>Kleia</title></head>` +
	`<body style="display:flex;height:100vh;margin:0;align-items:center;justify-content:center">` +
	`<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 24 24" fill="none" ` +
	`stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
	`<path d="M20 6 9 17l-5-5"/></svg></body></html>`

// callback is the provider's redirection: a code, or an error.
type callback struct {
	code, err string
}

// SignIn signs a client in with the provider: it listens on loopback,
// opens the consent page with open (the system browser), waits for the
// provider's redirection with the right state, then exchanges its code
// against the PKCE verifier. A request with another state is answered 400
// and the wait goes on. The listener is closed when SignIn returns. The
// user refusing is ErrSignInDenied, no answer within SignInTimeout
// ErrSignInTimeout, a cancelled ctx its error.
func SignIn(ctx context.Context, p Provider, clientID, clientSecret string, open func(string) error) (Grant, error) {
	l, err := listen(p.RedirectHost)
	if err != nil {
		return Grant{}, err
	}
	state, err := newState()
	if err != nil {
		l.close()
		return Grant{}, err
	}
	verifier := oauth2.GenerateVerifier()
	cfg := p.config(clientID, clientSecret, l.redirect)
	answered := make(chan callback, 1)
	srv := &http.Server{Handler: redirectHandler(state, answered), ReadHeaderTimeout: 10 * time.Second}
	var served sync.WaitGroup
	for _, ln := range l.lns {
		served.Go(func() { _ = srv.Serve(ln) }) // ends with ErrServerClosed
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if srv.Shutdown(shutdown) != nil {
			_ = srv.Close()
		}
		served.Wait()
	}()

	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	for k, v := range p.AuthParams {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	if err := open(cfg.AuthCodeURL(state, opts...)); err != nil {
		return Grant{}, fmt.Errorf("oauth: open the browser: %w", err)
	}
	timer := time.NewTimer(signInTimeout)
	defer timer.Stop()
	var cb callback
	select {
	case cb = <-answered:
	case <-ctx.Done():
		return Grant{}, fmt.Errorf("oauth: sign-in: %w", ctx.Err())
	case <-timer.C:
		return Grant{}, email.ErrSignInTimeout
	}
	if cb.err != "" || cb.code == "" {
		return Grant{}, fmt.Errorf("%w (%s)", email.ErrSignInDenied, safeCode(cb.err))
	}
	tok, err := cfg.Exchange(tokenContext(ctx), cb.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Grant{}, tokenError(ctx, err)
	}
	if tok.RefreshToken == "" {
		return Grant{}, fmt.Errorf("%w: no refresh token was handed out", email.ErrAuthFailed)
	}
	return Grant{RefreshToken: tok.RefreshToken, AccessToken: tok.AccessToken, Expiry: tok.Expiry, Scopes: scopes(tok)}, nil
}

// redirectHandler answers the provider's redirection at the root path: the
// first request with the right state is taken, every other one is answered
// 400.
func redirectHandler(state string, answered chan<- callback) http.Handler {
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/" ||
			subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		taken := false
		once.Do(func() { taken = true })
		if !taken {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(callbackPage))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		answered <- callback{code: q.Get("code"), err: q.Get("error")}
	})
}

// loopback is the listener of the redirect URI.
type loopback struct {
	lns      []net.Listener
	redirect string
}

func (l loopback) close() {
	for _, ln := range l.lns {
		_ = ln.Close()
	}
}

// listen opens the loopback listener on a random port of 127.0.0.1, and on
// the same port of [::1] for "localhost" when it can.
func listen(host string) (loopback, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return loopback{}, fmt.Errorf("oauth: listen on loopback: %w", err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	l := loopback{lns: []net.Listener{ln}}
	if host != "localhost" {
		l.redirect = "http://127.0.0.1:" + port
		return l, nil
	}
	l.redirect = "http://localhost:" + port
	if ln6, err := lc.Listen(context.Background(), "tcp", "[::1]:"+port); err == nil {
		l.lns = append(l.lns, ln6)
	}
	return l, nil
}

// newState is 32 random bytes, base64url.
func newState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("oauth: state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// errNoRefreshToken: the keychain holds no refresh token for the account.
var errNoRefreshToken = errors.New("oauth: no refresh token stored")
