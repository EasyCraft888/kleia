package modelhttp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// manualTimer is a watchdog timer the test fires by hand.
type manualTimer struct {
	mu      sync.Mutex
	run     func()
	resets  int
	stopped bool
}

func (timer *manualTimer) Reset(time.Duration) bool {
	timer.mu.Lock()
	defer timer.mu.Unlock()
	timer.resets++
	return true
}

func (timer *manualTimer) Stop() bool {
	timer.mu.Lock()
	defer timer.mu.Unlock()
	timer.stopped = true
	return true
}

func (timer *manualTimer) fire() { timer.run() }

func (timer *manualTimer) state() (resets int, stopped bool) {
	timer.mu.Lock()
	defer timer.mu.Unlock()
	return timer.resets, timer.stopped
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (run roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return run(request)
}

// watched returns a transport around inner whose watchdog is a manual timer.
func watched(inner roundTripFunc) (*Transport, *manualTimer) {
	clock := &manualTimer{}
	transport := &Transport{Inner: inner, Inactivity: time.Minute, afterFunc: func(_ time.Duration, run func()) timer {
		clock.run = run
		return clock
	}}
	return transport, clock
}

func get(t *testing.T, ctx context.Context) *http.Request {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://model.test/v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func response(request *http.Request, body io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: body, Request: request}
}

// chunkedBody returns its chunks one read each, then calls stall.
type chunkedBody struct {
	chunks [][]byte
	stall  func() (int, error)
	closed bool
}

func (body *chunkedBody) Read(buffer []byte) (int, error) {
	if len(body.chunks) == 0 {
		return body.stall()
	}
	count := copy(buffer, body.chunks[0])
	body.chunks = body.chunks[1:]
	return count, nil
}

func (body *chunkedBody) Close() error {
	body.closed = true
	return nil
}

func expectTimeout(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ports.ErrModelTimeout) || !errors.Is(err, ports.ErrModelUnreachable) {
		t.Fatalf("error %v, expected a timeout", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("error %v reads as a cancellation", err)
	}
}

func TestTheWaitsAreFixed(t *testing.T) {
	if ConnectTimeout != 10*time.Second || InactivityTimeout != 120*time.Second {
		t.Fatalf("waits %s and %s, expected 10s and 2m0s", ConnectTimeout, InactivityTimeout)
	}
	client := NewClient()
	if client.Timeout != 0 {
		t.Fatalf("overall limit %s, expected none", client.Timeout)
	}
	transport, ok := client.Transport.(*Transport)
	if !ok || transport.Inactivity != InactivityTimeout {
		t.Fatalf("transport %#v, expected the watchdog of %s", client.Transport, InactivityTimeout)
	}
	inner, ok := transport.Inner.(*http.Transport)
	if !ok || inner.TLSHandshakeTimeout != ConnectTimeout || inner.ResponseHeaderTimeout != 0 || inner.DialContext == nil {
		t.Fatalf("inner transport %#v, expected the connection limited to %s", transport.Inner, ConnectTimeout)
	}
}

func TestAConnectionThatNeverCompletesTimesOut(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu          sync.Mutex
		connections []net.Conn
	)
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, connection := range connections {
			_ = connection.Close()
		}
	})
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connections = append(connections, connection) // accepted, never answered
			mu.Unlock()
		}
	}()
	inner := newInner(50 * time.Millisecond)
	inner.Proxy = nil
	client := &http.Client{Transport: &Transport{Inner: inner, Inactivity: time.Minute}}
	request := get(t, context.Background())
	request.URL.Scheme, request.URL.Host = "https", listener.Addr().String()
	got, err := client.Do(request)
	if got != nil {
		_ = got.Body.Close()
	}
	expectTimeout(t, err)
}

func TestAProviderSilentBeforeAnsweringTimesOut(t *testing.T) {
	var timer *manualTimer
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		timer.fire()
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	got, err := transport.RoundTrip(get(t, context.Background()))
	if got != nil {
		t.Fatalf("response %v, expected none", got)
	}
	expectTimeout(t, err)
	if _, stopped := timer.state(); !stopped {
		t.Fatal("the watchdog is still running")
	}
}

func TestAnAnswerThatStopsTimesOutAfterWhatCame(t *testing.T) {
	var timer *manualTimer
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		return response(request, &chunkedBody{chunks: [][]byte{[]byte("Hel"), []byte("lo")}, stall: func() (int, error) {
			timer.fire()
			<-request.Context().Done()
			return 0, request.Context().Err()
		}}), nil
	})
	got, err := transport.RoundTrip(get(t, context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = got.Body.Close() }()
	data, err := io.ReadAll(got.Body)
	if string(data) != "Hello" {
		t.Fatalf("read %q, expected Hello", data)
	}
	expectTimeout(t, err)
	if resets, _ := timer.state(); resets != 2 {
		t.Fatalf("%d resets, expected one per chunk", resets)
	}
}

func TestAnAnswerReadToTheEndEndsTheRequest(t *testing.T) {
	var sent context.Context
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		sent = request.Context()
		return response(request, io.NopCloser(strings.NewReader("done"))), nil
	})
	got, err := transport.RoundTrip(get(t, context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(got.Body); err != nil || string(data) != "done" {
		t.Fatalf("read %q %v, expected done", data, err)
	}
	if _, stopped := timer.state(); !stopped || sent.Err() == nil {
		t.Fatalf("stopped %v, context %v: expected the request ended without Close", stopped, sent.Err())
	}
	_ = got.Body.Close()
}

func TestClosingWithoutReadingEndsTheRequest(t *testing.T) {
	var sent context.Context
	body := &chunkedBody{}
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		sent = request.Context()
		return response(request, body), nil
	})
	got, err := transport.RoundTrip(get(t, context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if _, stopped := timer.state(); !stopped || sent.Err() == nil || !body.closed {
		t.Fatalf("stopped %v, context %v, closed %v: expected the request ended", stopped, sent.Err(), body.closed)
	}
}

func TestTheCallersCancellationStaysOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	transport, _ := watched(func(request *http.Request) (*http.Response, error) {
		cancel()
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	_, err := transport.RoundTrip(get(t, ctx))
	if !errors.Is(err, context.Canceled) || errors.Is(err, ports.ErrModelTimeout) {
		t.Fatalf("error %v, expected the cancellation", err)
	}
}

func TestTheCallersDeadlineIsNotRelabelled(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancel()
	transport, _ := watched(func(*http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	})
	_, err := transport.RoundTrip(get(t, ctx))
	if errors.Is(err, ports.ErrModelTimeout) {
		t.Fatalf("error %v, expected the caller's deadline as it is", err)
	}
}

func TestAConnectionTimeoutIsATimeout(t *testing.T) {
	dial := &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	transport, _ := watched(func(*http.Request) (*http.Response, error) { return nil, dial })
	_, err := transport.RoundTrip(get(t, context.Background()))
	expectTimeout(t, err)
	if !errors.Is(err, dial) {
		t.Fatalf("error %v lost its cause", err)
	}
}

func TestAnotherErrorPassesThrough(t *testing.T) {
	refused := errors.New("connection refused")
	transport, _ := watched(func(*http.Request) (*http.Response, error) { return nil, refused })
	_, err := transport.RoundTrip(get(t, context.Background()))
	if !errors.Is(err, refused) || errors.Is(err, ports.ErrModelTimeout) {
		t.Fatalf("error %v, expected %v as it is", err, refused)
	}
}

func TestSendingTheRequestCountsAsActivity(t *testing.T) {
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		if _, err := io.ReadAll(request.Body); err != nil {
			return nil, err
		}
		again, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		if _, err := io.ReadAll(again); err != nil {
			return nil, err
		}
		return response(request, http.NoBody), nil
	})
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://model.test/v1", bytes.NewReader([]byte("prompt")))
	if err != nil {
		t.Fatal(err)
	}
	got, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = got.Body.Close()
	if resets, _ := timer.state(); resets != 2 {
		t.Fatalf("%d resets, expected one per read of the request body", resets)
	}
}

func TestAResetAfterTheEndDoesNotRearm(t *testing.T) {
	transport, timer := watched(func(request *http.Request) (*http.Response, error) {
		return response(request, http.NoBody), nil
	})
	got, err := transport.RoundTrip(get(t, context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	_ = got.Body.Close()
	got.Body.(*responseBody).watchdog.reset()
	if resets, _ := timer.state(); resets != 0 {
		t.Fatalf("%d resets after the end, expected none", resets)
	}
}
