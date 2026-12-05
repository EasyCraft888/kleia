package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/gateway"
)

// upstreamProbes are the health probes of the configured upstreams, for
// GET /health (ADR 0097): each asks the upstream's own health route, as
// compose.yaml's healthchecks do; Qdrant, reached over gRPC, is probed by
// opening a connection. An upstream left unconfigured has no probe.
func upstreamProbes(config gateway.Config) []gateway.HealthProbe {
	client := &http.Client{}
	var probes []gateway.HealthProbe
	for _, upstream := range []struct{ name, baseURL, path string }{
		{"embeddings", config.EmbeddingsURL, "/health"},
		{"docling", config.DoclingURL, "/health"},
		{"pandoc", config.PandocURL, "/version"},
		{"speaches", config.SpeachesURL, "/health"},
		{"light_model", config.LightModelURL, "/health"},
	} {
		if upstream.baseURL != "" {
			probes = append(probes, gateway.HealthProbe{Name: upstream.name, Check: httpProbe(client, upstream.baseURL+upstream.path)})
		}
	}
	if config.QdrantURL != "" {
		probes = append(probes, gateway.HealthProbe{Name: "qdrant", Check: tcpProbe(config.QdrantURL, qdrant.DefaultPort)})
	}
	return probes
}

// httpProbe succeeds when GET address answers 2xx before ctx ends.
func httpProbe(client *http.Client, address string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return fmt.Errorf("probe %s: %w", address, err)
		}
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("probe %s: %w", address, err)
		}
		defer func() { _ = response.Body.Close() }()
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		if response.StatusCode < 200 || response.StatusCode > 299 {
			return fmt.Errorf("probe %s: status %d", address, response.StatusCode)
		}
		return nil
	}
}

// tcpProbe succeeds when the host of rawURL accepts a connection before
// ctx ends, on its port or defaultPort.
func tcpProbe(rawURL, defaultPort string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		parsed, err := url.Parse(rawURL)
		if err != nil {
			return fmt.Errorf("probe %s: %w", rawURL, err)
		}
		port := parsed.Port()
		if port == "" {
			port = defaultPort
		}
		connection, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(parsed.Hostname(), port))
		if err != nil {
			return fmt.Errorf("probe %s: %w", rawURL, err)
		}
		return connection.Close() //nolint:wrapcheck // the probe succeeded
	}
}
