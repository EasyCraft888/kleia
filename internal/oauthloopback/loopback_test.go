package oauthloopback

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, u string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestAwaitTakesTheFirstAnswerWithTheState(t *testing.T) {
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(l.Redirect, "http://127.0.0.1:") {
		t.Fatalf("redirect %s", l.Redirect)
	}
	cb, err := l.Await(context.Background(), "s1", time.Minute, func() error {
		go func() {
			if c := get(t, l.Redirect+"/?state=other&code=x"); c != http.StatusBadRequest {
				t.Errorf("wrong state: %d", c)
			}
			if c := get(t, l.Redirect+"/elsewhere?state=s1&code=x"); c != http.StatusBadRequest {
				t.Errorf("wrong path: %d", c)
			}
			get(t, l.Redirect+"/?state=s1&code=c1&iss=https%3A%2F%2Fas.example")
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if cb != (Callback{Code: "c1", Iss: "https://as.example"}) {
		t.Errorf("callback %+v", cb)
	}
	var d net.Dialer
	if conn, err := d.DialContext(context.Background(), "tcp", strings.TrimPrefix(l.Redirect, "http://")); err == nil {
		_ = conn.Close()
		t.Error("the listener is still open")
	}
}

func TestSecondAnswerIsRefused(t *testing.T) {
	h := handler("s", make(chan Callback, 1))
	srv := &http.Server{Handler: h, ReadHeaderTimeout: time.Second}
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(l.lns[0]) }()
	defer func() { _ = srv.Close() }()
	if c := get(t, l.Redirect+"/?state=s&code=1"); c != http.StatusOK {
		t.Errorf("first: %d", c)
	}
	if c := get(t, l.Redirect+"/?state=s&code=2"); c != http.StatusBadRequest {
		t.Errorf("second: %d", c)
	}
}

func TestAwaitTimeoutCancelAndBrowserFailure(t *testing.T) {
	none := func() error { return nil }
	l, _ := Listen("127.0.0.1", 0)
	if _, err := l.Await(context.Background(), "s", 20*time.Millisecond, none); !errors.Is(err, ErrTimeout) {
		t.Errorf("timeout: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l, _ = Listen("127.0.0.1", 0)
	if _, err := l.Await(ctx, "s", time.Minute, none); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	boom := errors.New("no browser")
	l, _ = Listen("127.0.0.1", 0)
	if _, err := l.Await(context.Background(), "s", time.Minute, func() error { return boom }); !errors.Is(err, boom) {
		t.Errorf("browser: %v", err)
	}
}

func TestLocalhostListensOnBothLoopbacks(t *testing.T) {
	l, err := Listen("localhost", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if !strings.HasPrefix(l.Redirect, "http://localhost:") {
		t.Errorf("redirect %s", l.Redirect)
	}
	if len(l.lns) == 2 && !strings.HasPrefix(l.lns[1].Addr().String(), "[::1]:") {
		t.Errorf("second listener on %s", l.lns[1].Addr())
	}
	if len(l.lns) == 2 && l.lns[0].Addr().(*net.TCPAddr).Port != l.lns[1].Addr().(*net.TCPAddr).Port {
		t.Error("[::1] on another port")
	}
}

func TestFixedPortAndBusyPort(t *testing.T) {
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.lns[0].Addr().(*net.TCPAddr).Port
	if _, err := Listen("127.0.0.1", port); err == nil {
		t.Error("a busy port is taken twice")
	}
	if s, err := NewState(); err != nil || len(s) != 43 {
		t.Errorf("state %q %v", s, err)
	}
}
