package sandboxed_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/sandboxed"
	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.LLM = (*sandboxed.Adapter)(nil)

// llamaServer is a fake llama-server on a unix socket in a short folder
// (socket paths are limited to about a hundred bytes). It answers
// /v1/chat/completions with a recorded stream, or with status.
type llamaServer struct {
	socket string

	mu      sync.Mutex
	headers []http.Header
	paths   []string
}

func newLlamaServer(t *testing.T, recorded string, status int) *llamaServer {
	t.Helper()
	dir, err := os.MkdirTemp("", "kl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := &llamaServer{socket: filepath.Join(dir, "s.sock")}
	ln, err := net.Listen("unix", s.socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.headers = append(s.headers, r.Header.Clone())
		s.paths = append(s.paths, r.URL.Path)
		s.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			http.Error(w, "unavailable", status)
			return
		}
		data, err := os.ReadFile(filepath.Join("testdata", recorded))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(data)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return s
}

func (s *llamaServer) requests() (headers []http.Header, paths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]http.Header(nil), s.headers...), append([]string(nil), s.paths...)
}

func complete(t *testing.T, a *sandboxed.Adapter) []ports.Event {
	t.Helper()
	ch, err := a.Complete(context.Background(), ports.Request{
		Model:    "qwen3.gguf",
		Messages: []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "hi"}}}},
		Tools:    []ports.ToolSpec{{Name: "notes.search", InputSchema: []byte(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []ports.Event
	for e := range ch {
		out = append(out, e)
	}
	return out
}

func adapterOn(t *testing.T, socket string) *sandboxed.Adapter {
	t.Helper()
	a, err := sandboxed.New(sandboxed.Config{
		Model:    "qwen3.gguf",
		Endpoint: func() (string, bool) { return socket, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A tool call in the stream is a ToolCall event: the provider emits only the
// events of the port, and runs nothing (ADR 0005).
func TestCompleteEmitsTextAndToolCallEvents(t *testing.T) {
	srv := newLlamaServer(t, "llama_tool.sse", 0)
	events := complete(t, adapterOn(t, srv.socket))

	var text strings.Builder
	var calls []ports.ToolCall
	var done *ports.Done
	for _, e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			text.WriteString(e.Text)
		case ports.ToolCall:
			calls = append(calls, e)
		case ports.Done:
			done = &e
		case ports.Failure:
			t.Fatalf("failure: %v", e.Err)
		default:
			t.Errorf("unexpected event %T", e)
		}
	}
	if text.String() != "Let me look. " {
		t.Errorf("text %q", text.String())
	}
	if len(calls) != 1 || calls[0].Name != "notes.search" || string(calls[0].Args) != `{"q":"budget"}` || calls[0].ID != "call_1" {
		t.Errorf("calls %+v", calls)
	}
	if done == nil || done.Reason != ports.StopToolUse || done.Usage.InputTokens != 40 || done.Usage.OutputTokens != 14 {
		t.Errorf("done %+v", done)
	}
}

// The unix socket is the only access control: no credential is sent, and the
// request goes to the llama-server's OpenAI-compatible route.
func TestCompleteSendsNoAuthorizationAndUsesTheCompletionsRoute(t *testing.T) {
	srv := newLlamaServer(t, "llama_text.sse", 0)
	complete(t, adapterOn(t, srv.socket))
	headers, paths := srv.requests()
	if len(headers) != 1 || paths[0] != "/v1/chat/completions" {
		t.Fatalf("paths %v", paths)
	}
	if got := headers[0].Get("Authorization"); got != "" {
		t.Errorf("Authorization %q", got)
	}
}

func TestCapabilitiesOfferTools(t *testing.T) {
	a := adapterOn(t, "/nowhere.sock")
	if caps := a.Capabilities(); !caps.Tools || caps.ContextWindow <= 0 {
		t.Errorf("capabilities %+v", caps)
	}
}

// Complete dials what the holder started; with no process running it fails
// cleanly and starts nothing (the provider has no way to start one).
func TestCompleteWithoutARunningProcessFails(t *testing.T) {
	a, err := sandboxed.New(sandboxed.Config{Model: "qwen3.gguf", Endpoint: func() (string, bool) { return "", false }})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := a.Complete(context.Background(), ports.Request{Model: "qwen3.gguf"})
	if err != nil {
		return
	}
	var failed bool
	for e := range ch {
		if _, ok := e.(ports.Failure); ok {
			failed = true
		}
	}
	if !failed {
		t.Error("no failure without a process")
	}
}
