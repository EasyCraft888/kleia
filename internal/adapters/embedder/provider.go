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
	opts ProviderOptions
}

var _ ports.Embedder = (*Provider)(nil)

// NewProvider checks the options and returns the embedder.
func NewProvider(opts ProviderOptions) (*Provider, error) {
	if opts.Provider.Kind != "openai" || opts.Provider.BaseURL == "" {
		return nil, fmt.Errorf("%w: %s (%s)", ErrUnsupportedProvider, opts.Provider.ID, opts.Provider.Kind)
	}
	if opts.Model == "" || opts.Dimensions < 0 || (opts.Dimensions == 0 && !opts.Unsized) {
		return nil, fmt.Errorf("embedder: provider %s: a model and its dimensions are required", opts.Provider.ID)
	}
	if opts.Provider.APIKey != "" && opts.Secrets == nil {
		return nil, errors.New("embedder: no keychain for the provider's key")
	}
	if opts.Client == nil {
		opts.Client = &Client{}
	}
	return &Provider{opts: opts}, nil
}

// Model names the provider's model, prefixed by the provider: the same
// model name on two providers is two models for the index.
func (p *Provider) Model() ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: p.opts.Provider.ID + "/" + p.opts.Model, Dimensions: p.opts.Dimensions}
}

// Embed sends texts to the provider. A failure writes one line to the
// application log (LogFailure).
func (p *Provider) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := p.embed(ctx, purpose, texts)
	if err != nil {
		LogFailure(p.opts.Provider.ID, err)
	}
	return vectors, err
}

func (p *Provider) embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	key, err := providerKey(ctx, p.opts.Provider, p.opts.Secrets)
	if err != nil {
		return nil, err
	}
	pre := p.opts.DocumentPrefix
	if purpose == ports.EmbedQuery {
		pre = p.opts.QueryPrefix
	}
	return p.opts.Client.Embed(ctx, Target{
		BaseURL: p.opts.Provider.BaseURL, APIKey: key, Model: p.opts.Model, Dimensions: p.opts.Dimensions,
	}, withPrefix(texts, pre))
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

func withPrefix(texts []string, p string) []string {
	if p == "" {
		return texts
	}
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = p + t
	}
	return out
}
