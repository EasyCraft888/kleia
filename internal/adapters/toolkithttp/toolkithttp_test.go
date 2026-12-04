package toolkithttp_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/toolkithttp"
	"github.com/easycraft/kleia/internal/gateway"
)

type fixedHealth gateway.Health

func (fixed fixedHealth) Health(context.Context) gateway.Health { return gateway.Health(fixed) }

func get(t *testing.T, handler http.Handler, method, path string) (*http.Response, string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	response := recorder.Result()
	body, _ := io.ReadAll(response.Body)
	return response, string(body)
}

func TestHealthAnswersEachUpstreamsStatus(t *testing.T) {
	up := toolkithttp.Handler(fixedHealth{Healthy: true, Upstreams: []gateway.UpstreamHealth{{Name: "docling", Healthy: true}, {Name: "redis", Healthy: true}}})
	response, body := get(t, up, http.MethodGet, "/health")
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" {
		t.Errorf("status %d, %v", response.StatusCode, response.Header)
	}
	var got struct {
		Status    string            `json:"status"`
		Upstreams map[string]string `json:"upstreams"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Status != "ok" || got.Upstreams["docling"] != "ok" || got.Upstreams["redis"] != "ok" {
		t.Errorf("body %s: %v", body, err)
	}

	down := toolkithttp.Handler(fixedHealth{Upstreams: []gateway.UpstreamHealth{{Name: "docling", Healthy: true}, {Name: "speaches"}}})
	response, body = get(t, down, http.MethodGet, "/health")
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("an upstream down: status %d", response.StatusCode)
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Status != "down" || got.Upstreams["docling"] != "ok" || got.Upstreams["speaches"] != "down" {
		t.Errorf("body %s: %v", body, err)
	}

	alone := toolkithttp.Handler(fixedHealth{Healthy: true})
	if _, body = get(t, alone, http.MethodGet, "/health"); body != `{"status":"ok","upstreams":{}}`+"\n" {
		t.Errorf("no upstream: %s", body)
	}
}

// ADR 0097: /health is the only HTTP route of the gateway. A new path
// answered here is a decision to take in a new ADR, not a test to change.
func TestHealthIsTheOnlyRoute(t *testing.T) {
	handler := toolkithttp.Handler(fixedHealth{Healthy: true})
	for _, path := range []string{"/", "/health/", "/health/docling", "/healthz", "/metrics", "/v1/health", "/kleia.toolkit.v1.Toolkit/Info"} {
		if response, _ := get(t, handler, http.MethodGet, path); response.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status %d", path, response.StatusCode)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
		if response, _ := get(t, handler, method, "/health"); response.StatusCode != http.StatusMethodNotAllowed || response.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /health: status %d", method, response.StatusCode)
		}
	}
	if response, body := get(t, handler, http.MethodHead, "/health"); response.StatusCode != http.StatusOK || body != "" {
		t.Errorf("HEAD /health: status %d, body %q", response.StatusCode, body)
	}
}

// The server answers the route on a real port, and nothing else.
func TestTheServerAnswersTheRoute(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := toolkithttp.NewServer(fixedHealth{Healthy: true})
	go func() { _ = httpServer.Serve(listener) }()
	defer httpServer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for path, want := range map[string]int{"/health": http.StatusOK, "/": http.StatusNotFound} {
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listener.Addr().String()+path, nil)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("GET %s: status %d", path, response.StatusCode)
		}
	}
}
