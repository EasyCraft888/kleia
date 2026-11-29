// Command toolkit-gateway is the Kleia toolkit gateway (ADR 0084): the one
// way into the self-hosted toolkit, over gRPC (h2c; TLS ends in front of
// it). It is a composition root: it reads its environment
// (gateway.LoadConfig), builds the upstreams as ports and the jobs' stores
// (Redis, required, and the upload directory), and serves the gateway's
// core through the server adapter.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/pandoc"
	"github.com/easycraft/kleia/internal/adapters/redis"
	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/adapters/uploaddir"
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	deps, closeStores, err := jobStores(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeStores()
	deps.Upstreams, deps.Version = up, version
	g := gateway.New(deps)
	srv := server.New(g, gateway.SingleKey(cfg.APIKey))

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}
	// grpc-go serves h2c (HTTP/2 without TLS) on a plain listener: what a
	// proxy reaches with scheme=h2c.
	slog.Info("toolkit gateway listening", "address", lis.Addr().String(), "version", version,
		"capabilities", g.Info().Capabilities, "keyed", cfg.APIKey != "")

	served := make(chan error, 2)
	go func() { served <- srv.Serve(lis) }()
	// The jobs: recovery first, then the sweeper and the workers.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	go func() {
		if err := g.Run(jobsCtx); err != nil {
			served <- fmt.Errorf("jobs: %w", err)
		}
	}()
	select {
	case err := <-served:
		srv.Stop()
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
	if cfg.DoclingURL != "" {
		up.Documents = docling.Extractor(cfg.DoclingURL, docling.Options{ID: ports.KleiaToolkit, Timeout: cfg.Limits.Documents.Timeout})
	}
	if cfg.PandocURL != "" {
		books, err := pandoc.New(pandoc.Options{ID: ports.KleiaToolkit, URL: cfg.PandocURL, Timeout: cfg.Limits.Books.Timeout})
		if err != nil {
			return up, fmt.Errorf("pandoc upstream: %w", err)
		}
		up.Books = books
	}
	if cfg.SpeachesURL != "" {
		t, err := speaches(cfg)
		if err != nil {
			return up, fmt.Errorf("speaches upstream: %w", err)
		}
		up.Transcriber, up.TranscriptionModel = t, cfg.TranscriptionModel
	}
	return up, nil
}

// speaches is the transcription upstream: the remote transcriber on
// speaches' OpenAI audio API, the recording whole, with no ffmpeg and no
// key, and an HTTP client with no timeout: the job's context sets the
// deadline (KLEIA_TOOLKIT_SPEACHES_TIMEOUT). Its upload limit is the
// gateway's audio limit, the one a speaches 413 reports.
func speaches(cfg gateway.Config) (ports.Transcriber, error) {
	model := cfg.TranscriptionModel
	if model == "" {
		model = gateway.DefaultTranscriptionModel
	}
	t, err := remotetranscriber.New(remotetranscriber.Options{
		Provider:       ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: cfg.SpeachesURL + "/v1", Local: true},
		Model:          model,
		HTTP:           &http.Client{},
		MaxUploadBytes: cfg.Limits.AudioBytes,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // wrapped by upstreams
	}
	return t, nil
}

// jobStores connects the jobs' and uploads' stores: Redis, required, and
// the upload directory. close closes Redis.
func jobStores(ctx context.Context, cfg gateway.Config) (gateway.Deps, func(), error) {
	if cfg.RedisURL == "" {
		return gateway.Deps{}, nil, errors.New("KLEIA_TOOLKIT_REDIS_URL is required: the jobs are kept in Redis")
	}
	files, err := uploaddir.Open(cfg.UploadDir)
	if err != nil {
		return gateway.Deps{}, nil, fmt.Errorf("upload directory: %w", err)
	}
	c, err := redis.Open(ctx, cfg.RedisURL)
	if err != nil {
		return gateway.Deps{}, nil, err //nolint:wrapcheck // already says what is wrong
	}
	return gateway.Deps{
		JobStore: redis.NewJobs(c), JobEvents: redis.NewEvents(c), Uploads: redis.NewUploads(c), UploadFiles: files,
		Errors: wire.Registry{}, Limits: cfg.Limits,
	}, func() { _ = c.Close() }, nil
}
