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
	// LightModel serves the light model of the micro-features
	// (llama-server, ADR 0098): no tool, thinking off.
	LightModel ports.LLM
	// LightModelName is the one model LightModel serves; empty is
	// ports.ToolkitLightModel.
	LightModelName string
}

// Info describes the gateway (Toolkit.Info).
type Info struct {
	Version     string
	APIRevision uint32
	// Capabilities are the configured upstreams only, in a fixed order.
	Capabilities []ports.Capability
}

// Dependencies are what New needs.
type Dependencies struct {
	Upstreams Upstreams
	// Version is the gateway's build version.
	Version string
	// Probes check the upstreams and stores for Health; none: the gateway
	// alone is healthy.
	Probes []HealthProbe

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
	// Every ticks every interval for the sweeper, until stop; nil is a
	// time.Ticker.
	Every func(interval time.Duration) (ticks <-chan time.Time, stop func())
	// Limits are the jobs' and uploads' limits; a zero field is its
	// default (DefaultLimits).
	Limits Limits
	// LightModelRate is the light model calls one identity may make per
	// minute; zero is DefaultLightModelRate.
	LightModelRate int
	// Log receives the jobs' and the light model's log lines; nil is
	// slog.Default().
	Log *slog.Logger
}

// Gateway applies the toolkit's rules over its upstreams. It is safe for
// concurrent use.
type Gateway struct {
	upstreams Upstreams
	version   string

	mu         sync.Mutex
	dimensions int           // the embedding model's dimensions, measured once
	measuring  chan struct{} // closed when the measure in progress ends; nil when none

	indexMu sync.Mutex
	indexes map[indexKey]Index // the opened indexes, never evicted

	engine *jobEngine // nil: neither documents nor transcription

	health *healthState

	lightModel *lightModelState
}

// New returns the gateway over the dependencies' upstreams.
func New(dependencies Dependencies) *Gateway {
	if dependencies.Upstreams.EmbeddingModel == "" {
		dependencies.Upstreams.EmbeddingModel = ports.ToolkitEmbeddingModel
	}
	if dependencies.Upstreams.TranscriptionModel == "" {
		dependencies.Upstreams.TranscriptionModel = DefaultTranscriptionModel
	}
	if dependencies.Upstreams.Collection == "" {
		dependencies.Upstreams.Collection = DefaultCollection
	}
	if dependencies.Upstreams.LightModelName == "" {
		dependencies.Upstreams.LightModelName = ports.ToolkitLightModel
	}
	return &Gateway{
		upstreams: dependencies.Upstreams, version: dependencies.Version,
		engine: newJobEngine(dependencies), health: newHealthState(dependencies),
		lightModel: newLightModelState(dependencies),
	}
}

// Info returns the gateway's version, API revision and capabilities.
func (gateway *Gateway) Info() Info {
	capabilities := []ports.Capability{}
	if gateway.upstreams.Embedder != nil {
		capabilities = append(capabilities, ports.CapabilityEmbedding)
	}
	if gateway.engine != nil && (gateway.upstreams.Documents != nil || gateway.upstreams.Books != nil) {
		capabilities = append(capabilities, ports.CapabilityDocumentAnalysis)
	}
	if gateway.engine != nil && gateway.upstreams.Transcriber != nil {
		capabilities = append(capabilities, ports.CapabilityTranscription)
	}
	if gateway.upstreams.Index != nil {
		capabilities = append(capabilities, ports.CapabilityVectorStore)
	}
	if gateway.upstreams.LightModel != nil {
		capabilities = append(capabilities, ports.CapabilityLightModel)
	}
	return Info{Version: gateway.version, APIRevision: APIRevision, Capabilities: capabilities}
}

// Embed returns one vector per text with the served model. model is the
// model the client expects: empty or the served one, otherwise
// settings.provider_unsupported and nothing is embedded.
func (gateway *Gateway) Embed(ctx context.Context, model string, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if gateway.upstreams.Embedder == nil {
		return nil, notConfigured(ports.CapabilityEmbedding)
	}
	if model != "" && model != gateway.upstreams.EmbeddingModel {
		return nil, fmt.Errorf("gateway: model not served: %w", unsupported(ports.CapabilityEmbedding))
	}
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := gateway.upstreams.Embedder.Embed(ctx, purpose, texts)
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
func (gateway *Gateway) EmbeddingModel(ctx context.Context) (ports.EmbeddingModel, error) {
	if gateway.upstreams.Embedder == nil {
		return ports.EmbeddingModel{}, notConfigured(ports.CapabilityEmbedding)
	}
	for {
		gateway.mu.Lock()
		if gateway.dimensions > 0 {
			dimensions := gateway.dimensions
			gateway.mu.Unlock()
			return ports.EmbeddingModel{ID: gateway.upstreams.EmbeddingModel, Dimensions: dimensions}, nil
		}
		if gateway.measuring == nil {
			gateway.measuring = make(chan struct{})
			gateway.mu.Unlock()
			return gateway.measure(ctx)
		}
		wait := gateway.measuring
		gateway.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: %w", ctx.Err())
		}
	}
}

// measure embeds probeText and caches the size of its vector; it ends the
// measure in progress whatever the outcome.
func (gateway *Gateway) measure(ctx context.Context) (ports.EmbeddingModel, error) {
	dimensions := 0
	defer func() {
		gateway.mu.Lock()
		if dimensions > 0 {
			gateway.dimensions = dimensions
		}
		close(gateway.measuring)
		gateway.measuring = nil
		gateway.mu.Unlock()
	}()
	vectors, err := gateway.upstreams.Embedder.Embed(ctx, ports.EmbedDocument, []string{probeText})
	if err != nil {
		return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: %w", err)
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return ports.EmbeddingModel{}, fmt.Errorf("gateway: measure the model: no vector: %w", ports.ErrEmbeddingMismatch)
	}
	dimensions = len(vectors[0])
	return ports.EmbeddingModel{ID: gateway.upstreams.EmbeddingModel, Dimensions: dimensions}, nil
}

// unsupported is settings.provider_unsupported for the toolkit and capability.
func unsupported(capability ports.Capability) *errcode.Error {
	return errcode.New(errcode.SettingsProviderUnsupported, "id", ports.KleiaToolkit, "capability", string(capability))
}

// notConfigured is ErrNotConfigured, coded settings.provider_unsupported.
func notConfigured(capability ports.Capability) error {
	return fmt.Errorf("gateway: %s: %w", capability, errcode.Wrap(errcode.SettingsProviderUnsupported, ErrNotConfigured,
		"id", ports.KleiaToolkit, "capability", string(capability)))
}
