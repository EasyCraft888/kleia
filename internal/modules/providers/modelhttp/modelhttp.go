// Package modelhttp is the HTTP client of the model providers (F1-3): it
// gives up on a provider that sends nothing in time. Connecting (dial and
// TLS handshake) is limited to ConnectTimeout; once the request is sent, a
// watchdog gives up after InactivityTimeout without data in either
// direction, the wait for the response headers and the first token
// included. There is no overall limit: a long answer whose chunks keep
// coming is never cut. Both values are fixed, not a setting. Activity is
// what the caller reads: a consumer that stops reading the response for
// InactivityTimeout is treated as a stalled provider.
//
// A timeout is a ports.ErrModelTimeout, which the adapters report as an
// unreachable provider that is never retried on its own.
package modelhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

const (
	// ConnectTimeout bounds the connection to the provider: dial, then TLS
	// handshake.
	ConnectTimeout = 10 * time.Second
	// InactivityTimeout bounds the time without data, from the request sent
	// to the end of the answer.
	InactivityTimeout = 120 * time.Second

	keepAlive = 30 * time.Second
)

// errStalled is the cause of a request the watchdog gave up on.
var errStalled = errors.New("modelhttp: stalled")

// NewClient returns the model client: the default transport (proxy from the
// environment, HTTP/2) with the connection limited to ConnectTimeout, behind
// a watchdog of InactivityTimeout, without overall limit.
func NewClient() *http.Client {
	return &http.Client{Transport: &Transport{Inner: newInner(ConnectTimeout), Inactivity: InactivityTimeout}}
}

// newInner is the default transport whose connection is limited to connect.
// The wait for the headers is left to the watchdog, which counts the first
// token too.
func newInner(connect time.Duration) *http.Transport {
	var inner *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		inner = base.Clone()
	} else {
		inner = &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true}
	}
	inner.DialContext = (&net.Dialer{Timeout: connect, KeepAlive: keepAlive}).DialContext
	inner.TLSHandshakeTimeout = connect
	inner.ResponseHeaderTimeout = 0
	return inner
}

// Transport gives up on a request after Inactivity without data: no byte of
// the request body sent, no byte of the response read. The request is then
// cancelled and fails with a ports.ErrModelTimeout. A connection timeout of
// Inner is a ports.ErrModelTimeout too. The response counts as received only
// when the caller reads it: a caller that stops reading for Inactivity is
// treated as a stall.
type Transport struct {
	Inner      http.RoundTripper // nil: http.DefaultTransport
	Inactivity time.Duration     // zero: InactivityTimeout

	// afterFunc arms the watchdog; nil: time.AfterFunc. Replaced only by the
	// package's tests, to control time.
	afterFunc func(time.Duration, func()) timer
}

// timer is the watchdog's clock, a *time.Timer in production.
type timer interface {
	Reset(duration time.Duration) bool
	Stop() bool
}

// RoundTrip implements http.RoundTripper.
func (transport *Transport) RoundTrip(request *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(request.Context())
	guard := transport.watch(func() { cancel(errStalled) })
	clone := request.Clone(ctx)
	if clone.Body != nil && clone.Body != http.NoBody {
		clone.Body = &activityBody{inner: clone.Body, watchdog: guard}
	}
	if request.GetBody != nil {
		clone.GetBody = func() (io.ReadCloser, error) {
			body, err := request.GetBody()
			if err != nil || body == nil || body == http.NoBody {
				return body, err //nolint:wrapcheck // the request's own GetBody, as the caller wrote it
			}
			return &activityBody{inner: body, watchdog: guard}, nil
		}
	}
	response, err := transport.inner().RoundTrip(clone)
	if err != nil {
		guard.stop()
		cause := context.Cause(ctx)
		cancel(nil)
		return nil, transport.failure(request, cause, err)
	}
	response.Body = &responseBody{
		activityBody: activityBody{inner: response.Body, watchdog: guard},
		ctx:          ctx, cancel: cancel, transport: transport,
	}
	return response, nil
}

func (transport *Transport) inner() http.RoundTripper {
	if transport.Inner == nil {
		return http.DefaultTransport
	}
	return transport.Inner
}

func (transport *Transport) inactivity() time.Duration {
	if transport.Inactivity <= 0 {
		return InactivityTimeout
	}
	return transport.Inactivity
}

// watch arms the watchdog of a request: give up runs after the inactivity
// without data.
func (transport *Transport) watch(giveUp func()) *watchdog {
	afterFunc := transport.afterFunc
	if afterFunc == nil {
		afterFunc = func(duration time.Duration, run func()) timer { return time.AfterFunc(duration, run) }
	}
	inactivity := transport.inactivity()
	return &watchdog{timer: afterFunc(inactivity, giveUp), inactivity: inactivity}
}

// failure is the error of a request that got no response: a timeout when the
// watchdog gave up, or when Inner could not connect in time while the caller
// was still waiting (a caller's own deadline stays as it is); any other
// error as Inner returned it.
func (transport *Transport) failure(request *http.Request, cause, err error) error {
	if errors.Is(cause, errStalled) {
		return transport.stalled()
	}
	var netErr net.Error
	if request.Context().Err() == nil && errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%w: %w", ports.ErrModelTimeout, err)
	}
	return err //nolint:wrapcheck // a transport returns its inner transport's error as it is
}

// stalled is the error of a request the watchdog gave up on. It never wraps
// the inner error, a context.Canceled that would read as the user's
// cancellation.
func (transport *Transport) stalled() error {
	return fmt.Errorf("modelhttp: no data for %s: %w", transport.inactivity(), ports.ErrModelTimeout)
}

// watchdog is the timer of a request, reset by every byte that goes
// through, and stopped for good when the request ends.
type watchdog struct {
	mu         sync.Mutex
	timer      timer
	inactivity time.Duration
	stopped    bool
}

func (guard *watchdog) reset() {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if !guard.stopped {
		guard.timer.Reset(guard.inactivity)
	}
}

func (guard *watchdog) stop() {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.stopped = true
	guard.timer.Stop()
}

// activityBody resets the watchdog at every read that carries data: a
// request body being sent, or a response body being received.
type activityBody struct {
	inner    io.ReadCloser
	watchdog *watchdog
}

func (body *activityBody) Read(buffer []byte) (int, error) {
	count, err := body.inner.Read(buffer)
	if count > 0 {
		body.watchdog.reset()
	}
	return count, err //nolint:wrapcheck // io.EOF and the inner errors as they are
}

func (body *activityBody) Close() error {
	return body.inner.Close() //nolint:wrapcheck // the inner body's error as it is
}

// responseBody is the response of a watched request: it fails with a
// timeout when the watchdog gave up, and ends the request when read to the
// end or closed.
type responseBody struct {
	activityBody

	ctx       context.Context //nolint:containedctx // the request's context, whose cause tells a stall
	cancel    context.CancelCauseFunc
	transport *Transport
}

func (body *responseBody) Read(buffer []byte) (int, error) {
	count, err := body.activityBody.Read(buffer)
	switch {
	case err == nil:
	case errors.Is(err, io.EOF):
		body.watchdog.stop()
		body.cancel(nil)
	case errors.Is(context.Cause(body.ctx), errStalled):
		return count, body.transport.stalled()
	}
	return count, err
}

func (body *responseBody) Close() error {
	body.watchdog.stop()
	err := body.activityBody.Close()
	body.cancel(nil)
	return err
}
