// Command toolkit-gateway is the Kleia toolkit gateway (ADR 0084): the one
// way into the self-hosted toolkit, over gRPC (h2c; TLS ends in front of
// it). It is a composition root: it reads its environment
// (gateway.LoadConfig), builds the upstreams as ports, and serves the
// gateway's core through the server adapter.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

// stopGrace bounds the graceful stop: calls still running after it are cut.
const stopGrace = 10 * time.Second

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("toolkit gateway stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := gateway.LoadConfig(os.Getenv)
	if err != nil {
		return err //nolint:wrapcheck // already says what is wrong
	}
	up, err := upstreams(cfg)
	if err != nil {
		return err
	}
	indexes, err := indexUpstream(cfg)
	if err != nil {
		return err
	}
	defer indexes.close()
	if indexes != nil {
		up.Index, up.Collection = indexes.open, cfg.QdrantCollection
	}
	g := gateway.New(gateway.Deps{Upstreams: up, Version: version})
	srv := server.New(g, gateway.SingleKey(cfg.APIKey))

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}
	// grpc-go serves h2c (HTTP/2 without TLS) on a plain listener: what a
	// proxy reaches with scheme=h2c.
	slog.Info("toolkit gateway listening", "address", lis.Addr().String(), "version", version,
		"capabilities", g.Info().Capabilities, "keyed", cfg.APIKey != "")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(lis) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	slog.Info("toolkit gateway stopping")
	stopped := make(chan struct{})
	go func() {
		srv.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(stopGrace):
		srv.Stop()
	}
	return nil
}

// upstreams builds the configured upstreams; an empty URL leaves its
// capability unconfigured.
func upstreams(cfg gateway.Config) (gateway.Upstreams, error) {
	up := gateway.Upstreams{EmbeddingModel: cfg.EmbeddingModel}
	if cfg.EmbeddingsURL != "" {
		e, err := embedder.NewProvider(embedder.ProviderOptions{
			Provider: ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: cfg.EmbeddingsURL + "/v1", Local: true},
			Model:    cfg.EmbeddingModel,
			Unsized:  true,
		})
		if err != nil {
			return up, fmt.Errorf("embeddings upstream: %w", err)
		}
		up.Embedder = e
	}
	return up, nil
}
