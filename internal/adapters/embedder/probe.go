package embedder

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// probeText is the one document a probe sends.
const probeText = "Kleia"

// probeTimeout bounds a probe when neither its context nor its client sets
// a deadline: the user waits for the answer.
var probeTimeout = 30 * time.Second

// ProbeOptions name the model a probe asks for its vectors.
type ProbeOptions struct {
	Provider ports.ProviderConfig
	Model    string
	// Secrets holds the provider's key.
	Secrets ports.Secrets
	// Client sends the request; nil is a default Client.
	Client *Client
}

// Probe sends one document to a provider's model and returns the size of
// its vector: what the user's "Test" of an embedder shows. An answer
// without a vector is knowledge.embedder_no_vector; the other failures are
// the port's embedding errors, a timeout being ErrEmbeddingUnavailable. A
// failure writes one line to the application log (LogFailure).
func Probe(ctx context.Context, options ProbeOptions) (int, error) {
	dimensions, err := probe(ctx, options)
	if err != nil {
		LogFailure(options.Provider.ID, err)
	}
	return dimensions, err
}

func probe(ctx context.Context, options ProbeOptions) (int, error) {
	if options.Provider.Kind != "openai" || options.Provider.BaseURL == "" {
		return 0, fmt.Errorf("%w: %s (%s): %w", ErrUnsupportedProvider, options.Provider.ID, options.Provider.Kind, ports.ErrEmbeddingUnavailable)
	}
	key, err := providerKey(ctx, options.Provider, options.Secrets)
	if err != nil {
		return 0, err
	}
	client := options.Client
	if client == nil {
		client = &Client{}
	}
	if _, ok := ctx.Deadline(); !ok && (client.HTTP == nil || client.HTTP.Timeout == 0) {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, probeTimeout)
		defer cancel()
	}
	vectors, err := client.Embed(ctx, Target{BaseURL: options.Provider.BaseURL, APIKey: key, Model: options.Model}, []string{probeText})
	if errors.Is(err, context.DeadlineExceeded) {
		return 0, fmt.Errorf("embedder: probe %s/%s: %w: %w", options.Provider.ID, options.Model, ports.ErrEmbeddingUnavailable, err)
	}
	if errors.Is(err, ports.ErrEmbeddingMismatch) {
		return 0, fmt.Errorf("embedder: probe %s/%s: %w", options.Provider.ID, options.Model, errcode.Wrap(errcode.KnowledgeEmbedderNoVector, err))
	}
	if err != nil {
		return 0, fmt.Errorf("embedder: probe %s/%s: %w", options.Provider.ID, options.Model, err)
	}
	return len(vectors[0]), nil
}

// providerKey reads the provider's key; none without a reference.
func providerKey(ctx context.Context, provider ports.ProviderConfig, secrets ports.Secrets) (string, error) {
	if provider.APIKey == "" {
		return "", nil
	}
	if secrets == nil {
		return "", fmt.Errorf("embedder: no keychain for the key of %s: %w", provider.ID, ports.ErrEmbeddingUnauthorized)
	}
	key, err := secrets.Get(ctx, provider.APIKey)
	if err != nil {
		return "", fmt.Errorf("embedder: provider key: %w: %w", ports.ErrEmbeddingUnauthorized, err)
	}
	return key, nil
}
