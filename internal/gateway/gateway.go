// Package gateway is the core of the Kleia toolkit gateway (ADR 0084,
// cmd/toolkit-gateway): who is calling, which upstream serves a capability,
// and the rules the gateway applies before calling it. It imports only the
// standard library, internal/ports and internal/errcode (depguard): the
// gRPC server (internal/adapters/toolkitgrpc/server) translates for it,
// and the composition root hands it its upstreams as ports.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// APIRevision is the revision of kleia.toolkit.v1 this gateway serves
// (Toolkit.Info). It stays 1 until a release, then grows with each
// release that adds to the API; a client requires a minimum (E45-6).
const APIRevision uint32 = 1

// DefaultTranscriptionModel is the speech model the gateway serves when
// KLEIA_TOOLKIT_TRANSCRIPTION_MODEL names none. Only the server knows its
// model: the desktop sends none (ADR 0084, amended). compose.yaml's
// default for the same variable, which the speaches-model one-shot
// downloads, must stay equal to it.
const DefaultTranscriptionModel = "deepdml/faster-whisper-large-v3-turbo-ct2"

// ErrNotConfigured means the environment configures no upstream for the
// capability. It travels as settings.provider_unsupported
// {id: kleia_toolkit, capability}.
var ErrNotConfigured = errors.New("gateway: capability not configured")

// probeText is what the gateway embeds to measure its model's dimensions:
// a fixed word, never user content.
const probeText = "kleia"

// Upstreams are the services behind the gateway, one per capability. A
// nil upstream is a capability the environment does not configure.
type Upstreams struct {
	// Embedder serves the embedding capability (llama-server).
	Embedder ports.Embedder
	// EmbeddingModel is the one model Embedder serves; empty is
	// ports.ToolkitEmbeddingModel.
	EmbeddingModel string
	// Index opens the semantic index of a collection (the Qdrant adapter,
	// ADR 0083); it sends no request. Nil: no semantic index.
	Index func(collection string) (Index, error)
	// Collection is the base of the collections' names; empty is
	// DefaultCollection.
	Collection string
	// Documents converts every document but a book (docling-serve).
	Documents ports.TextExtractor
	// Books converts EPUB books, ports.EPUBMediaType (pandoc-server).
	Books ports.TextExtractor
	// Transcriber transcribes a recording whole (the remote transcriber on
	// speaches, without ffmpeg).
	Transcriber ports.Transcriber
	// TranscriptionModel is the one model Transcriber serves; empty is
	// DefaultTranscriptionModel.
	TranscriptionModel string
}

// Info describes the gateway (Toolkit.Info).
type Info struct {
	Version     string
	APIRevision uint32
	// Capabilities are the configured upstreams only, in a fixed order.
	Capabilities []ports.Capability
}

// Deps are what New needs.
type Deps struct {
	Upstreams Upstreams
	// Version is the gateway's build version.
	Version string

	// The jobs and uploads (Redis, a directory). Without all four, neither
	// the document capability nor transcription is served.
	JobStore    JobStore
	JobEvents   JobEvents
	Uploads     Uploads
	UploadFiles UploadFiles
	// Errors names the sentinels of a job's failure; nil names none.
	Errors JobErrors
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// NewID returns a new upload id, a UUID.
	NewID func() string
	// Every ticks every d for the sweeper, until stop; nil is a
	// time.Ticker.
	Every func(d time.Duration) (ticks <-chan time.Time, stop func())
	// Limits are the jobs' and uploads' limits; a zero field is its
	// default (DefaultLimits).
	Limits Limits
	// Log receives the jobs' log lines; nil is slog.Default().
	Log *slog.Logger
}

// Gateway applies the toolkit's rules over its upstreams. It is safe for
// concurrent use.
type Gateway struct {
	up      Upstreams
	version string

	mu        sync.Mutex
	dims      int           // the embedding model's dimensions, measured once
	measuring chan struct{} // closed when the measure in progress ends; nil when none

	indexMu sync.Mutex
	indexes map[indexKey]Index // the opened indexes, never evicted

	jobs *jobs // nil: neither documents nor transcription
}

// New returns the gateway over d's upstreams.
func New(d Deps) *Gateway {
	if d.Upstreams.EmbeddingModel == "" {
		d.Upstreams.EmbeddingModel = ports.ToolkitEmbeddingModel
	}
	if d.Upstreams.TranscriptionModel == "" {
		d.Upstreams.TranscriptionModel = DefaultTranscriptionModel
	}
	if d.Upstreams.Collection == "" {
		d.Upstreams.Collection = DefaultCollection
	}
	return &Gateway{up: d.Upstreams, version: d.Version, jobs: newJobs(d)}
}

// Info returns the gateway's version, API revision and capabilities.
func (g *Gateway) Info() Info {
	caps := []ports.Capability{}
	if g.up.Embedder != nil {
		caps = append(caps, ports.CapabilityEmbedding)
	}
	if g.jobs != nil && (g.up.Documents != nil || g.up.Books != nil) {
		caps = append(caps, ports.CapabilityDocumentAnalysis)
	}
	if g.jobs != nil && g.up.Transcriber != nil {
		caps = append(caps, ports.CapabilityTranscription)
	}
	if g.up.Index != nil {
		caps = append(caps, ports.CapabilityVectorStore)
	}
	return Info{Version: g.version, APIRevision: APIRevision, Capabilities: caps}
}

// Embed returns one vector per text with the served model. model is the
// model the client expects: empty or the served one, otherwise
// settings.provider_unsupported and nothing is embedded.
func (g *Gateway) Embed(ctx context.Context, model string, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if g.up.Embedder == nil {
		return nil, notConfigured(ports.CapabilityEmbedding)
	}
	if model != "" && model != g.up.EmbeddingModel {
		return nil, fmt.Errorf("gateway: model not served: %w", unsupported(ports.CapabilityEmbedding))
	}
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := g.up.Embedder.Embed(ctx, purpose, texts)
	if err != nil {
		return nil, fmt.Errorf("gateway: embed: %w", err)
	}
	return vectors, nil
}

// EmbeddingModel names the served model and the size of its vectors. The
// size is measured on first use by embedding probeText, then cached; a
// failed measure is retried at the next call. One call measures at a time,
// outside the lock: the others wait for it, or for their own ctx, then
// read the size or measure again.
func (g *Gateway) EmbeddingModel(ctx context.Context) (ports.EmbeddingModel, error) {
	if g.up.Embedder == nil {
		return ports.EmbeddingModel{}, notConfigured(ports.CapabilityEmbedding)
	}
	for {
		g.mu.Lock()
		if g.dims > 0 {
			dims := g.dims
			g.mu.Unlock()
			return ports.EmbeddingModel{ID: g.up.EmbeddingModel, Dimensions: dims}, nil
		}
		if g.measuring == nil {
			g.measuring = make(chan struct{})
			g.mu.Unlock()
			return g.measure(ctx)
		}
		wait := g.measuring
		g.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: %w", ctx.Err())
		}
	}
}

// measure embeds probeText and caches the size of its vector; it ends the
// measure in progress whatever the outcome.
func (g *Gateway) measure(ctx context.Context) (ports.EmbeddingModel, error) {
	dims := 0
	defer func() {
		g.mu.Lock()
		if dims > 0 {
			g.dims = dims
		}
		close(g.measuring)
		g.measuring = nil
		g.mu.Unlock()
	}()
	v, err := g.up.Embedder.Embed(ctx, ports.EmbedDocument, []string{probeText})
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: %w", err)
	}
	if len(v) != 1 || len(v[0]) == 0 {
		return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: no vector: %w", ports.ErrEmbeddingMismatch)
	}
	dims = len(v[0])
	return ports.EmbeddingModel{ID: g.up.EmbeddingModel, Dimensions: dims}, nil
}

// unsupported is settings.provider_unsupported for the toolkit and c.
func unsupported(c ports.Capability) *errcode.Error {
	return errcode.New(errcode.SettingsProviderUnsupported, "id", ports.KleiaToolkit, "capability", string(c))
}

// notConfigured is ErrNotConfigured, coded settings.provider_unsupported.
func notConfigured(c ports.Capability) error {
	return fmt.Errorf("gateway: %s: %w", c, errcode.Wrap(errcode.SettingsProviderUnsupported, ErrNotConfigured,
		"id", ports.KleiaToolkit, "capability", string(c)))
}
