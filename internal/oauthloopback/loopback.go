// Package oauthloopback is the redirect side of an OAuth 2.0 sign-in from a
// desktop app (RFC 8252): a listener on the loopback interface that waits
// for the authorization server to send the browser back with a code. It is
// shared by the email module (ADR 0027) and the MCP client (ADR 0044), and
// imports neither: it knows nothing of providers, tokens or the keychain.
package oauthloopback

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
)

// Timeout bounds a sign-in: the user has this long to consent in the
// browser.
const Timeout = 5 * time.Minute

// ErrTimeout means no answer came back within the timeout.
var ErrTimeout = errors.New("oauth: the sign-in did not complete in time")

// callbackPage is what the browser shows once the provider redirected back
// to Kleia: no words, so nothing to translate (ADR 0027), whatever the
// outcome.
const callbackPage = `<!doctype html><html><head><meta charset="utf-8"><title>Kleia</title></head>` +
	`<body style="display:flex;height:100vh;margin:0;align-items:center;justify-content:center">` +
	`<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 24 24" fill="none" ` +
	`stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
	`<path d="M20 6 9 17l-5-5"/></svg></body></html>`

// Callback is the provider's redirection: a code, or an error. Iss is the
// issuer it names (RFC 9207), when it names one.
type Callback struct {
	Code, Error, Iss string
}

// Listener is the listener of the redirect URI. It is bound as soon as
// Listen returns, so a browser sent to Redirect before Await serves is
// queued, not refused.
type Listener struct {
	lns []net.Listener
	// Redirect is the redirect URI: http://127.0.0.1:<port> or
	// http://localhost:<port>, root path.
	Redirect string
}

// Listen opens the listener on port of 127.0.0.1 (0: a random one), and on
// the same port of [::1] when host is "localhost" and it can.
func Listen(host string, port int) (*Listener, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("oauth: listen on loopback: %w", err)
	}
	p := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	l := &Listener{lns: []net.Listener{ln}}
	if host != "localhost" {
		l.Redirect = "http://127.0.0.1:" + p
		return l, nil
	}
	l.Redirect = "http://localhost:" + p
	if ln6, err := lc.Listen(context.Background(), "tcp", "[::1]:"+p); err == nil {
		l.lns = append(l.lns, ln6)
	}
	return l, nil
}

// Close closes the listener; Await closes it too.
func (l *Listener) Close() {
	for _, ln := range l.lns {
		_ = ln.Close()
	}
}

// Await serves the redirect URI, calls open (which sends the browser to the
// consent page), then waits for the first request at the root path with
// the right state. Every other request is answered 400 and the wait goes
// on. The listener is closed when Await returns. No answer within timeout
// is ErrTimeout, a cancelled ctx its error, a failing open its error.
func (l *Listener) Await(ctx context.Context, state string, timeout time.Duration, open func() error) (Callback, error) {
	defer l.Close()
	answered := make(chan Callback, 1)
	srv := &http.Server{Handler: handler(state, answered), ReadHeaderTimeout: 10 * time.Second}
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
	if err := open(); err != nil {
		return Callback{}, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case cb := <-answered:
		return cb, nil
	case <-ctx.Done():
		return Callback{}, fmt.Errorf("oauth: sign-in: %w", ctx.Err())
	case <-timer.C:
		return Callback{}, ErrTimeout
	}
}

// handler answers the provider's redirection at the root path: the first
// request with the right state is taken, every other one is answered 400.
func handler(state string, answered chan<- Callback) http.Handler {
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
		answered <- Callback{Code: q.Get("code"), Error: q.Get("error"), Iss: q.Get("iss")}
	})
}

// NewState is 32 random bytes, base64url.
func NewState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("oauth: state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
