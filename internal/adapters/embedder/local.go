package embedder

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/ports"
)

// Failures of the local embedder, on top of the port's: both are also
// ports.ErrEmbeddingUnavailable.
var (
	// ErrRuntimeMissing means this build embeds no llama-server.
	ErrRuntimeMissing = errors.New("embedder: no local runtime in this build")
	// ErrModelDownload means the model could not be downloaded or did not
	// match its checksum.
	ErrModelDownload = errors.New("embedder: model download failed")
)

// LocalOptions configure the local embedder. Only Models and Runtime are
// required: the zero value of the rest is the default model and delays.
type LocalOptions struct {
	// Model is the model to run; zero is embedmodel.Granite.
	Model embedmodel.Spec
	// Models downloads the model into the models folder.
	Models *embedmodel.Downloader
	// Runtime returns the path of a verified llama-server (llamaserver.Install
	// of the embedded payload).
	Runtime func() (string, error)
	// Supervisor, IdleTimeout and StartTimeout go to the llamaserver.Server.
	Supervisor   string
	IdleTimeout  time.Duration
	StartTimeout time.Duration
	// Env is added to the server's environment (tests).
	Env []string
	// Progress, if set, follows the model download.
	Progress func(embedmodel.Progress)
	// Client sends the requests; nil is a default Client.
	Client *Client
}

// Local is the default embedder: the downloaded model in the embedded
// llama-server, started on demand. It works with no configuration.
type Local struct {
	opts LocalOptions
	// life ends on Close: the calls in progress, a model download included,
	// stop with it.
	life context.Context
	end  context.CancelFunc

	mu     sync.Mutex
	server *llamaserver.Server
}

var _ ports.Embedder = (*Local)(nil)

// NewLocal returns the local embedder; nothing starts before the first
// Embed.
func NewLocal(opts LocalOptions) *Local {
	if opts.Model.ID == "" {
		opts.Model = embedmodel.Granite
	}
	if opts.Client == nil {
		opts.Client = &Client{}
	}
	life, end := context.WithCancel(context.Background())
	return &Local{opts: opts, life: life, end: end}
}

// Model returns the local model and the size of its vectors.
func (l *Local) Model() ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: l.opts.Model.ID, Dimensions: l.opts.Model.Dimensions}
}

// Embed downloads the model if needed, starts the server if needed, and
// embeds texts with the model's prompt for the purpose.
func (l *Local) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(l.life, cancel)()
	server, err := l.ensureServer(ctx)
	if err != nil {
		return nil, err
	}
	ep, release, err := server.Acquire(ctx)
	if err != nil {
		if errors.Is(err, llamaserver.ErrRuntimeMissing) {
			return nil, fmt.Errorf("%w: %w: %w", ErrRuntimeMissing, ports.ErrEmbeddingUnavailable, err)
		}
		return nil, fmt.Errorf("embedder: local server: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	defer release()
	return l.opts.Client.Embed(ctx, Target{
		BaseURL: ep.BaseURL + "/v1", APIKey: ep.APIKey, Model: l.opts.Model.ID, Dimensions: l.opts.Model.Dimensions,
	}, withPrefix(texts, prefix(l.opts.Model, purpose)))
}

// ensureServer downloads the model once, then builds the server on it. The
// download holds no lock: Running and Close do not wait for it, and each
// caller waits for it with its own ctx.
func (l *Local) ensureServer(ctx context.Context) (*llamaserver.Server, error) {
	if server, err := l.current(); server != nil || err != nil {
		return server, err
	}
	path, err := l.opts.Models.Ensure(ctx, l.opts.Model, l.opts.Progress)
	if err != nil {
		if l.life.Err() != nil {
			return nil, closedError()
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("embedder: %w", ctx.Err())
		}
		return nil, fmt.Errorf("%w: %w: %w", ErrModelDownload, ports.ErrEmbeddingUnavailable, err)
	}
	args := []string{
		"--model", path,
		// A chunk must fit in one batch: embedding models are not causal.
		"--ctx-size", "8192", "--batch-size", "2048", "--ubatch-size", "2048",
	}
	if l.opts.Model.Pooling != "" {
		args = append(args, "--pooling", l.opts.Model.Pooling)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.life.Err() != nil {
		return nil, closedError()
	}
	if l.server != nil {
		return l.server, nil // built by a caller whose download ended first
	}
	l.server = llamaserver.New(llamaserver.Options{
		Executable: l.opts.Runtime, Args: args, Supervisor: l.opts.Supervisor,
		IdleTimeout: l.opts.IdleTimeout, StartTimeout: l.opts.StartTimeout, Env: l.opts.Env,
	})
	return l.server, nil
}

// current returns the server once built, or why there is none after Close.
func (l *Local) current() (*llamaserver.Server, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.life.Err() != nil {
		return nil, closedError()
	}
	return l.server, nil
}

func closedError() error {
	return fmt.Errorf("embedder: local server: %w: %w", ports.ErrEmbeddingUnavailable, llamaserver.ErrClosed)
}

// Running tells whether the local server runs.
func (l *Local) Running() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.server != nil && l.server.Running()
}

// Close stops the local server, and the calls in progress: a model
// download stops once no caller waits for it.
func (l *Local) Close() error {
	l.mu.Lock()
	l.end()
	server := l.server
	l.mu.Unlock()
	if server == nil {
		return nil
	}
	if err := server.Close(); err != nil {
		return fmt.Errorf("embedder: %w", err)
	}
	return nil
}

func prefix(m embedmodel.Spec, purpose ports.EmbedPurpose) string {
	if purpose == ports.EmbedQuery {
		return m.QueryPrefix
	}
	return m.DocumentPrefix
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
