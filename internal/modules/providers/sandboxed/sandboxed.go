// Package sandboxed implements the LLM port for a model run by a sandboxed
// llama-server (ADR 0041). The process cannot open a connection of its own
// and listens on a unix socket Kleia chose; the socket is the only access
// control, so no credential is sent. The adapter only speaks to a process
// someone else started (the catalog): it never starts one, and it emits only
// the events of the port, a tool call being run by the host (ADR 0005).
package sandboxed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// Config tunes the adapter.
type Config struct {
	// Model is the model name used when the request does not give one.
	Model string
	// Endpoint returns the unix socket of the running process, read at each
	// call; false when no process is running.
	Endpoint func() (socket string, ok bool)
}

// ErrNotRunning is the failure of a call made with no process running.
var ErrNotRunning = errors.New("sandboxed: no process is running")

// Adapter is the adapter of the sandboxed llama-server.
type Adapter struct {
	inner *openai.Adapter
}

// New creates the adapter.
func New(cfg Config) (*Adapter, error) {
	if cfg.Endpoint == nil {
		return nil, errors.New("sandboxed: endpoint required")
	}
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			socket, ok := cfg.Endpoint()
			if !ok {
				return nil, ErrNotRunning
			}
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}}
	// The host name is never resolved: every connection goes to the socket.
	inner, err := openai.New(nil, openai.Config{BaseURL: "http://sandbox/v1", Model: cfg.Model, HTTPClient: client})
	if err != nil {
		return nil, fmt.Errorf("sandboxed: %w", err)
	}
	return &Adapter{inner: inner}, nil
}

// Capabilities implements ports.LLM.
func (a *Adapter) Capabilities() ports.Capabilities { return a.inner.Capabilities() }

// Complete implements ports.LLM.
func (a *Adapter) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	ch, err := a.inner.Complete(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("sandboxed: %w", err)
	}
	return ch, nil
}
