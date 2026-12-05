// Command toolkit-gateway is the Kleia toolkit gateway (ADR 0084): the one
// way into the self-hosted toolkit, over gRPC (h2c; TLS ends in front of
// it). It is a composition root: it reads its environment
// (gateway.LoadConfig), builds the upstreams as ports and the jobs' stores
// (Redis, required, and the upload directory), and serves the gateway's
// core through the server adapter. On a second port it answers the
// gateway's one HTTP route, GET /health (ADR 0097).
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
	"github.com/easycraft/kleia/internal/adapters/toolkithttp"
	"github.com/easycraft/kleia/internal/adapters/uploaddir"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

// stopGrace bounds the graceful stop: calls still running after it are cut.
const stopGrace = 10 * time.Second

// lightModelTimeout bounds one light model call when the caller set no
// shorter deadline: a short answer of a model kept loaded.
const lightModelTimeout = time.Minute

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("toolkit gateway stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run() error {
	config, err := gateway.LoadConfig(os.Getenv)
	if err != nil {
		return err //nolint:wrapcheck // already says what is wrong
	}
	upstreams, err := buildUpstreams(config)
	if err != nil {
		return err
	}
	indexes, err := indexUpstream(config)
	if err != nil {
		return err
	}
	defer indexes.close()
	if indexes != nil {
		upstreams.Index, upstreams.Collection = indexes.open, config.QdrantCollection
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dependencies, closeStores, err := jobStores(ctx, config)
	if err != nil {
		return err
	}
	defer closeStores()
	dependencies.Upstreams, dependencies.Version = upstreams, version
	dependencies.LightModelRate = config.LightModelRate
	dependencies.Probes = append(upstreamProbes(config), dependencies.Probes...)
	toolkitGateway := gateway.New(dependencies)
	grpcServer := server.New(toolkitGateway, gateway.SingleKey(config.APIKey))

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", config.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", config.Listen, err)
	}
	// grpc-go serves h2c (HTTP/2 without TLS) on a plain listener: what a
	// proxy reaches with scheme=h2c.
	slog.Info("toolkit gateway listening", "address", listener.Addr().String(), "version", version,
		"capabilities", toolkitGateway.Info().Capabilities, "keyed", config.APIKey != "")

	// The gateway's one HTTP route, GET /health, on a port of its own: the
	// gRPC port serves gRPC only.
	healthListener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", config.HealthListen)
	if err != nil {
		_ = listener.Close()
		return fmt.Errorf("listen on %s: %w", config.HealthListen, err)
	}
	healthServer := toolkithttp.NewServer(toolkitGateway)
	defer func() { _ = healthServer.Close() }()
	slog.Info("toolkit gateway health route", "address", healthListener.Addr().String(), "path", toolkithttp.HealthPath)

	served := make(chan error, 3)
	go func() { served <- grpcServer.Serve(listener) }()
	go func() { served <- healthServer.Serve(healthListener) }()
	// The jobs: recovery first, then the sweeper and the workers.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	go func() {
		if err := toolkitGateway.Run(jobsCtx); err != nil {
			served <- fmt.Errorf("jobs: %w", err)
		}
	}()
	select {
	case err := <-served:
		grpcServer.Stop()
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	slog.Info("toolkit gateway stopping")
	stopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(stopGrace):
		grpcServer.Stop()
	}
	return nil
}

// buildUpstreams builds the configured buildUpstreams; an empty URL leaves its
// capability unconfigured.
func buildUpstreams(config gateway.Config) (gateway.Upstreams, error) {
	upstreams := gateway.Upstreams{EmbeddingModel: config.EmbeddingModel}
	if config.EmbeddingsURL != "" {
		embeddings, err := embedder.NewProvider(embedder.ProviderOptions{
			Provider: ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: config.EmbeddingsURL + "/v1", Local: true},
			Model:    config.EmbeddingModel,
			Unsized:  true,
		})
		if err != nil {
			return upstreams, fmt.Errorf("embeddings upstream: %w", err)
		}
		upstreams.Embedder = embeddings
	}
	if config.DoclingURL != "" {
		upstreams.Documents = docling.Extractor(config.DoclingURL, docling.Options{ID: ports.KleiaToolkit, Timeout: config.Limits.Documents.Timeout})
	}
	if config.PandocURL != "" {
		books, err := pandoc.New(pandoc.Options{ID: ports.KleiaToolkit, URL: config.PandocURL, Timeout: config.Limits.Books.Timeout})
		if err != nil {
			return upstreams, fmt.Errorf("pandoc upstream: %w", err)
		}
		upstreams.Books = books
	}
	if config.SpeachesURL != "" {
		transcriber, err := speaches(config)
		if err != nil {
			return upstreams, fmt.Errorf("speaches upstream: %w", err)
		}
		upstreams.Transcriber, upstreams.TranscriptionModel = transcriber, config.TranscriptionModel
	}
	if config.LightModelURL != "" {
		lightModel, err := lightModelUpstream(config)
		if err != nil {
			return upstreams, fmt.Errorf("light model upstream: %w", err)
		}
		upstreams.LightModel, upstreams.LightModelName = lightModel, ports.ToolkitLightModel
	}
	return upstreams, nil
}

// lightModelUpstream is the light model (ADR 0098): llama-server's
// OpenAI-compatible chat API, through the OpenAI-compatible provider
// adapter, with no key and no tool; the model is the alias llama-server
// serves it under (ports.ToolkitLightModel, compose.yaml).
func lightModelUpstream(config gateway.Config) (ports.LLM, error) {
	capabilities := ports.Capabilities{ContextWindow: ports.LightModelMaxInputTokens + ports.LightModelMaxAnswerTokens}
	adapter, err := openai.New(nil, openai.Config{
		ProviderID: ports.KleiaToolkit, BaseURL: config.LightModelURL + "/v1", Model: ports.ToolkitLightModel,
		Capabilities: &capabilities, HTTPClient: &http.Client{Timeout: lightModelTimeout},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // wrapped by buildUpstreams
	}
	return adapter, nil
}

// speaches is the transcription upstream: the remote transcriber on
// speaches' OpenAI audio API, the recording whole, with no ffmpeg and no
// key, and an HTTP client with no timeout: the job's context sets the
// deadline (KLEIA_TOOLKIT_SPEACHES_TIMEOUT). Its upload limit is the
// gateway's audio limit, the one a speaches 413 reports.
func speaches(config gateway.Config) (ports.Transcriber, error) {
	model := config.TranscriptionModel
	if model == "" {
		model = gateway.DefaultTranscriptionModel
	}
	transcriber, err := remotetranscriber.New(remotetranscriber.Options{
		Provider:       ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: config.SpeachesURL + "/v1", Local: true},
		Model:          model,
		HTTP:           &http.Client{},
		MaxUploadBytes: config.Limits.AudioBytes,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // wrapped by upstreams
	}
	return transcriber, nil
}

// jobStores connects the jobs' and uploads' stores: Redis, required, and
// the upload directory. close closes Redis.
func jobStores(ctx context.Context, config gateway.Config) (gateway.Dependencies, func(), error) {
	if config.RedisURL == "" {
		return gateway.Dependencies{}, nil, errors.New("KLEIA_TOOLKIT_REDIS_URL is required: the jobs are kept in Redis")
	}
	files, err := uploaddir.Open(config.UploadDirectory)
	if err != nil {
		return gateway.Dependencies{}, nil, fmt.Errorf("upload directory: %w", err)
	}
	redisClient, err := redis.Open(ctx, config.RedisURL)
	if err != nil {
		return gateway.Dependencies{}, nil, err //nolint:wrapcheck // already says what is wrong
	}
	return gateway.Dependencies{
		JobStore: redis.NewJobs(redisClient), JobEvents: redis.NewEvents(redisClient), Uploads: redis.NewUploads(redisClient), UploadFiles: files,
		Errors: wire.Registry{}, Limits: config.Limits,
		Probes: []gateway.HealthProbe{{Name: "redis", Check: func(ctx context.Context) error { return redisClient.Ping(ctx).Err() }}},
	}, func() { _ = redisClient.Close() }, nil
}
