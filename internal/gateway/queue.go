package gateway

import (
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
	name      string
	extractor ports.TextExtractor
	limits    Queue

	mu    sync.Mutex
	items []jobKey
	// ready holds at least one token per item: a worker takes a token,
	// then the head, if any (a cancelled job leaves its token behind).
	ready chan struct{}
}

func newQueue(name string, e ports.TextExtractor, l Queue) *queue {
	return &queue{name: name, extractor: e, limits: l, ready: make(chan struct{}, l.Size)}
}

// full tells the queue holds as many jobs as it may. Called under q.mu.
func (q *queue) full() bool { return len(q.items) >= q.limits.Size }

// push appends k. Called under q.mu, after full.
func (q *queue) push(k jobKey) {
	q.items = append(q.items, k)
	select {
	case q.ready <- struct{}{}:
	default: // as many tokens as the queue may hold items: one is left
	}
}

// pop removes the head, if any.
func (q *queue) pop() (jobKey, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return jobKey{}, false
	}
	k := q.items[0]
	q.items = q.items[1:]
	return k, true
}

// remove takes k out of the queue, if it is there.
func (q *queue) remove(k jobKey) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = slices.DeleteFunc(q.items, func(i jobKey) bool { return i == k })
}

// position is k's place in the queue, 1 first; 0 when it is not queued.
func (q *queue) position(k jobKey) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Index(q.items, k) + 1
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
}

const mib = 1 << 20

// DefaultLimits are the limits of a zero Limits field.
func DefaultLimits() Limits {
	return Limits{
		DocumentBytes: 100 * mib,
		ChunkBytes:    8 * mib,
		BudgetBytes:   2 << 30,
		// Under the server's 64 MiB send limit, with room for the framing.
		ResultBytes: 64*mib - 64<<10,
		Keepalive:   30 * time.Second,
		Sweep:       5 * time.Minute,
		Documents:   Queue{Workers: 1, Size: 16, Timeout: 300 * time.Second},
		Books:       Queue{Workers: 2, Size: 16, Timeout: 300 * time.Second},
	}
}

// withDefaults fills l's zero fields from DefaultLimits.
func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	pick := func(v, def int64) int64 {
		if v <= 0 {
			return def
		}
		return v
	}
	l.DocumentBytes = pick(l.DocumentBytes, d.DocumentBytes)
	l.ChunkBytes = pick(l.ChunkBytes, d.ChunkBytes)
	l.BudgetBytes = pick(l.BudgetBytes, d.BudgetBytes)
	l.ResultBytes = pick(l.ResultBytes, d.ResultBytes)
	l.Keepalive = time.Duration(pick(int64(l.Keepalive), int64(d.Keepalive)))
	l.Sweep = time.Duration(pick(int64(l.Sweep), int64(d.Sweep)))
	l.Documents = l.Documents.withDefaults(d.Documents)
	l.Books = l.Books.withDefaults(d.Books)
	return l
}

func (q Queue) withDefaults(d Queue) Queue {
	if q.Workers <= 0 {
		q.Workers = d.Workers
	}
	if q.Size <= 0 {
		q.Size = d.Size
	}
	if q.Timeout <= 0 {
		q.Timeout = d.Timeout
	}
	return q
}
