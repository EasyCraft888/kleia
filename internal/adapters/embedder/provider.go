package embedder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrUnsupportedProvider means the provider has no /v1/embeddings endpoint
// (an Anthropic provider), or no address.
var ErrUnsupportedProvider = errors.New("embedder: provider without embeddings")

// ProviderOptions configure an embedder on a provider of the settings.
type ProviderOptions struct {
	Provider ports.ProviderConfig
	// Model is the provider's embedding model; Dimensions the size of its
	// vectors.
	Model      string
	Dimensions int
	// Unsized accepts Dimensions 0: the vectors' size is not checked. The
	// toolkit gateway's upstream is built so: the gateway measures its
	// model itself and the desktop's client checks the size.
	Unsized bool
	// QueryPrefix and DocumentPrefix are added before a query and before a
	// document, for models that expect them.
	QueryPrefix, DocumentPrefix string
	// Secrets holds the provider's key, read at each request.
	Secrets ports.Secrets
	// Client sends the requests; nil is a default Client.
	Client *Client
}

// Provider is an embedder on an OpenAI-compatible provider of the settings
// (OpenAI, OpenRouter, LM Studio, Ollama). The indexed content leaves the
// machine when the provider is remote.
type Provider struct {
	options ProviderOptions
}

var _ ports.Embedder = (*Provider)(nil)

// NewProvider checks the options and returns the embedder.
func NewProvider(options ProviderOptions) (*Provider, error) {
	if options.Provider.Kind != "openai" || options.Provider.BaseURL == "" {
		return nil, fmt.Errorf("%w: %s (%s)", ErrUnsupportedProvider, options.Provider.ID, options.Provider.Kind)
	}
	if options.Model == "" || options.Dimensions < 0 || (options.Dimensions == 0 && !options.Unsized) {
		return nil, fmt.Errorf("embedder: provider %s: a model and its dimensions are required", options.Provider.ID)
	}
	if options.Provider.APIKey != "" && options.Secrets == nil {
		return nil, errors.New("embedder: no keychain for the provider's key")
	}
	if options.Client == nil {
		options.Client = &Client{}
	}
	return &Provider{options: options}, nil
}

// Model names the provider's model, prefixed by the provider: the same
// model name on two providers is two models for the index.
func (provider *Provider) Model() ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: provider.options.Provider.ID + "/" + provider.options.Model, Dimensions: provider.options.Dimensions}
}

// Embed sends texts to the provider. A failure writes one line to the
// application log (LogFailure).
func (provider *Provider) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := provider.embed(ctx, purpose, texts)
	if err != nil {
		LogFailure(provider.options.Provider.ID, err)
	}
	return vectors, err
}

func (provider *Provider) embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	key, err := providerKey(ctx, provider.options.Provider, provider.options.Secrets)
	if err != nil {
		return nil, err
	}
	prefix := provider.options.DocumentPrefix
	if purpose == ports.EmbedQuery {
		prefix = provider.options.QueryPrefix
	}
	return provider.options.Client.Embed(ctx, Target{
		BaseURL: provider.options.Provider.BaseURL, APIKey: key, Model: provider.options.Model, Dimensions: provider.options.Dimensions,
	}, withPrefix(texts, prefix))
}

// LogFailure writes the failure of a provider of the embedding capability
// to the application log (ADR 0057): the capability, the provider's id and
// the error code, never the texts sent nor the key. A cancellation is no
// failure of the provider.
func LogFailure(provider string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	code := Code(err)
	if coded, ok := errcode.As(err); ok {
		code = coded.Code
	}
	slog.Warn("provider call failed", "capability", string(ports.CapabilityEmbedding), "provider", provider, "code", string(code))
}

func withPrefix(texts []string, prefix string) []string {
	if prefix == "" {
		return texts
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = prefix + text
	}
	return out
}
