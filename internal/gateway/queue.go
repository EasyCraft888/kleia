package gateway

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// jobKey names a job: its owner and its id.
type jobKey struct {
	owner Identity
	id    string
}

// queue is one upstream's bounded in-process FIFO and its workers' limits.
// Only the keys are queued: the records are the JobStore's. It holds for
// one gateway process (ADR 0084).
type queue struct {
	name       string
	capability ports.Capability
	// run calls the upstream on a job's upload.
	run    func(ctx context.Context, job Job, data []byte) (jobResult, error)
	limits Queue

	mu    sync.Mutex
	items []jobKey
	// ready holds at least one token per item: a worker takes a token,
	// then the head, if any (a cancelled job leaves its token behind).
	ready chan struct{}
}

// jobResult is what an upstream answered: a document's text or a
// recording's transcript.
type jobResult struct {
	text       *ports.ExtractedText
	transcript *ports.Transcript
}

// newQueue is the queue of a document upstream.
func newQueue(name string, extractor ports.TextExtractor, limits Queue) *queue {
	return &queue{
		name: name, capability: ports.CapabilityDocumentAnalysis, limits: limits, ready: make(chan struct{}, limits.Size),
		run: func(ctx context.Context, job Job, data []byte) (jobResult, error) {
			text, err := extractor.Extract(ctx, data, job.MediaType)
			return jobResult{text: &text}, err //nolint:wrapcheck // wrapped by execute
		},
	}
}

// newTranscriptionQueue is the queue of the transcription upstream: the
// recording whole, with the job's language and duration limit.
func newTranscriptionQueue(transcriber ports.Transcriber, limits Queue) *queue {
	return &queue{
		name: upstreamSpeaches, capability: ports.CapabilityTranscription, limits: limits, ready: make(chan struct{}, limits.Size),
		run: func(ctx context.Context, job Job, data []byte) (jobResult, error) {
			transcript, err := transcriber.Transcribe(ctx, ports.TranscribeRequest{Data: data, Language: job.Language, MaxDuration: job.MaxDuration}, nil)
			if err != nil {
				return jobResult{}, err //nolint:wrapcheck // wrapped by execute
			}
			transcript.Provider = ""
			return jobResult{transcript: &transcript}, nil
		},
	}
}

// full tells the queue holds as many jobs as it may. Called under queue.mu.
func (queue *queue) full() bool { return len(queue.items) >= queue.limits.Size }

// push appends key. Called under queue.mu, after full.
func (queue *queue) push(key jobKey) {
	queue.items = append(queue.items, key)
	select {
	case queue.ready <- struct{}{}:
	default: // as many tokens as the queue may hold items: one is left
	}
}

// pop removes the head, if any.
func (queue *queue) pop() (jobKey, bool) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if len(queue.items) == 0 {
		return jobKey{}, false
	}
	key := queue.items[0]
	queue.items = queue.items[1:]
	return key, true
}

// remove takes key out of the queue, if it is there.
func (queue *queue) remove(key jobKey) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.items = slices.DeleteFunc(queue.items, func(queued jobKey) bool { return queued == key })
}

// position is key's place in the queue, 1 first; 0 when it is not queued.
func (queue *queue) position(key jobKey) int {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	return slices.Index(queue.items, key) + 1
}

// Queue sets one upstream's queue: its workers, how many jobs may wait,
// and how long one job may run.
type Queue struct {
	Workers int
	Size    int
	Timeout time.Duration
}

// Limits are the jobs' and uploads' limits.
type Limits struct {
	// DocumentBytes bounds a document's upload (100 MiB).
	DocumentBytes int64
	// AudioBytes bounds a recording's upload
	// (KLEIA_TOOLKIT_AUDIO_MAX_BYTES, 256 MiB).
	AudioBytes int64
	// ChunkBytes bounds one Append's chunk (8 MiB).
	ChunkBytes int64
	// BudgetBytes bounds the uploads on disk together
	// (KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES).
	BudgetBytes int64
	// ResultBytes bounds a result: one the gateway cannot send in one
	// message is refused as too large, never cut.
	ResultBytes int64
	// Keepalive is how often Watch sends the progress when nothing
	// changes (about 30 s).
	Keepalive time.Duration
	// Sweep is how often the sweeper removes orphaned upload files.
	Sweep time.Duration
	// Documents is docling-serve's queue
	// (KLEIA_TOOLKIT_DOCLING_WORKERS, _QUEUE, _TIMEOUT).
	Documents Queue
	// Books is pandoc-server's queue (KLEIA_TOOLKIT_PANDOC_…).
	Books Queue
	// Transcriptions is speaches' queue (KLEIA_TOOLKIT_SPEACHES_…). Its
	// timeout, 115 min, stays below the desktop's cap for the default
	// max_audio_minutes of 60 (twice the duration).
	Transcriptions Queue
}

const mebibyte = 1 << 20

// DefaultLimits are the limits of a zero Limits field.
func DefaultLimits() Limits {
	return Limits{
		DocumentBytes: 100 * mebibyte,
		AudioBytes:    256 * mebibyte,
		ChunkBytes:    8 * mebibyte,
		BudgetBytes:   2 << 30,
		// Under the server's 64 MiB send limit, with room for the framing.
		ResultBytes: 64*mebibyte - 64<<10,
		Keepalive:   30 * time.Second,
		Sweep:       5 * time.Minute,
		Documents:   Queue{Workers: 1, Size: 16, Timeout: 300 * time.Second},
		Books:       Queue{Workers: 2, Size: 16, Timeout: 300 * time.Second},
		// Transcriptions: one speaches worker, 115 min per recording.
		Transcriptions: Queue{Workers: 1, Size: 16, Timeout: 115 * time.Minute},
	}
}

// withDefaults fills limits' zero fields from DefaultLimits.
func (limits Limits) withDefaults() Limits {
	defaults := DefaultLimits()
	pick := func(value, fallback int64) int64 {
		if value <= 0 {
			return fallback
		}
		return value
	}
	limits.DocumentBytes = pick(limits.DocumentBytes, defaults.DocumentBytes)
	limits.AudioBytes = pick(limits.AudioBytes, defaults.AudioBytes)
	limits.ChunkBytes = pick(limits.ChunkBytes, defaults.ChunkBytes)
	limits.BudgetBytes = pick(limits.BudgetBytes, defaults.BudgetBytes)
	limits.ResultBytes = pick(limits.ResultBytes, defaults.ResultBytes)
	limits.Keepalive = time.Duration(pick(int64(limits.Keepalive), int64(defaults.Keepalive)))
	limits.Sweep = time.Duration(pick(int64(limits.Sweep), int64(defaults.Sweep)))
	limits.Documents = limits.Documents.withDefaults(defaults.Documents)
	limits.Books = limits.Books.withDefaults(defaults.Books)
	limits.Transcriptions = limits.Transcriptions.withDefaults(defaults.Transcriptions)
	return limits
}

func (settings Queue) withDefaults(defaults Queue) Queue {
	if settings.Workers <= 0 {
		settings.Workers = defaults.Workers
	}
	if settings.Size <= 0 {
		settings.Size = defaults.Size
	}
	if settings.Timeout <= 0 {
		settings.Timeout = defaults.Timeout
	}
	return settings
}
