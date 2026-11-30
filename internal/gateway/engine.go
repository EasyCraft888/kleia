package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The time-to-live of the records: every key has one, as volatile-lru
// requires.
const (
	// resultTTL keeps a finished job, its result and its events until the
	// client acknowledges it, at most.
	resultTTL = 15 * time.Minute
	// uploadTTL keeps an upload session nobody completes; each Append
	// renews it.
	uploadTTL = time.Hour
	// activeTTL keeps a queued or running job's record.
	activeTTL = 24 * time.Hour
)

// The upstreams' queue names, kept in a job's record.
const (
	upstreamDocling  = "docling"
	upstreamPandoc   = "pandoc"
	upstreamSpeaches = "speaches"
)

// errJobFailed is the cause of a stored failure with no sentinel.
var errJobFailed = errors.New("gateway: job failed")

// jobEngine runs the documents' uploads and jobEngine: the state machine over the
// JobStore, one queue per upstream and their workers.
type jobEngine struct {
	store   JobStore
	events  JobEvents
	uploads Uploads
	files   UploadFiles
	names   JobErrors
	now     func() time.Time
	newID   func() string
	every   func(time.Duration) (<-chan time.Time, func())
	limits  Limits
	log     *slog.Logger
	queues  map[string]*queue

	// uploadMu serializes the budget check and Create, the Appends and the
	// sweep: no file is swept between its Create and its session.
	uploadMu sync.Mutex
	// submitMu serializes Submit: a job id is created once.
	submitMu sync.Mutex
	// stateMu serializes the read-modify-write of a job's record.
	stateMu sync.Mutex

	mu      sync.Mutex
	running map[jobKey]context.CancelFunc
	// waiters are the jobs being watched: the channel closed at each one's
	// next change, and how many watches hold it. A job no one watches has
	// no entry.
	waiters map[jobKey]*waiter
}

// newJobEngine is the job engine of dependencies; nil when they lack one of the four stores.
func newJobEngine(dependencies Dependencies) *jobEngine {
	if dependencies.JobStore == nil || dependencies.JobEvents == nil || dependencies.Uploads == nil || dependencies.UploadFiles == nil {
		return nil
	}
	engine := &jobEngine{
		store: dependencies.JobStore, events: dependencies.JobEvents, uploads: dependencies.Uploads, files: dependencies.UploadFiles, names: dependencies.Errors,
		now: dependencies.Now, newID: dependencies.NewID, every: dependencies.Every, limits: dependencies.Limits.withDefaults(), log: dependencies.Log,
		queues: map[string]*queue{}, running: map[jobKey]context.CancelFunc{}, waiters: map[jobKey]*waiter{},
	}
	if engine.now == nil {
		engine.now = time.Now
	}
	if engine.newID == nil {
		engine.newID = newUUID
	}
	if engine.every == nil {
		engine.every = func(interval time.Duration) (<-chan time.Time, func()) {
			ticker := time.NewTicker(interval)
			return ticker.C, ticker.Stop
		}
	}
	if engine.log == nil {
		engine.log = slog.Default()
	}
	if dependencies.Upstreams.Documents != nil {
		engine.queues[upstreamDocling] = newQueue(upstreamDocling, dependencies.Upstreams.Documents, engine.limits.Documents)
	}
	if dependencies.Upstreams.Books != nil {
		engine.queues[upstreamPandoc] = newQueue(upstreamPandoc, dependencies.Upstreams.Books, engine.limits.Books)
	}
	if dependencies.Upstreams.Transcriber != nil {
		engine.queues[upstreamSpeaches] = newTranscriptionQueue(dependencies.Upstreams.Transcriber, engine.limits.Transcriptions)
	}
	return engine
}

// ownerOf is the caller's identity, which the server's interceptor set.
func ownerOf(ctx context.Context) (Identity, error) {
	id, ok := IdentityFrom(ctx)
	if !ok || id == "" {
		return "", fmt.Errorf("gateway: no identity: %w", ErrUnauthenticated)
	}
	return id, nil
}

// ttlOf is how long a record in state is kept.
func ttlOf(state JobState) time.Duration {
	if state.Terminal() || state == JobLost {
		return resultTTL
	}
	return activeTTL
}

// record writes job and appends its state to its events, then wakes its
// watchers. Called under stateMu.
func (engine *jobEngine) record(ctx context.Context, job Job) error {
	ttl := ttlOf(job.State)
	if err := engine.store.Put(ctx, job, ttl); err != nil {
		return fmt.Errorf("gateway: save the job: %w", err)
	}
	if _, err := engine.events.Append(ctx, job.Owner, job.ID, job.State, ttl); err != nil {
		return fmt.Errorf("gateway: record the job's event: %w", err)
	}
	engine.notify(jobKey{job.Owner, job.ID})
	return nil
}

// change moves the job key to the state to, through the state machine,
// mutate filling the fields that go with it. A change the state machine
// refuses is ErrInvalidTransition, logged.
func (engine *jobEngine) change(ctx context.Context, key jobKey, to JobState, mutate func(*Job)) (Job, error) {
	engine.stateMu.Lock()
	defer engine.stateMu.Unlock()
	job, err := engine.store.Get(ctx, key.owner, key.id)
	if err != nil {
		return Job{}, fmt.Errorf("gateway: read the job: %w", err)
	}
	from := job.State
	if err := transition(from, to); err != nil {
		engine.log.Warn("toolkit job: transition refused", "job", key.id, "identity", string(key.owner), "from", string(from), "to", string(to))
		return job, err
	}
	job.State = to
	if mutate != nil {
		mutate(&job)
	}
	if err := engine.record(ctx, job); err != nil {
		return job, err
	}
	engine.log.Info("toolkit job", "job", key.id, "identity", string(key.owner), "upstream", job.Upstream,
		"from", string(from), "to", string(to))
	return job, nil
}

// waiter is the wake-up of a watched job.
type waiter struct {
	changed chan struct{}
	watches int
}

// watch registers a watch of key and returns its end, which drops key's entry
// with its last watch.
func (engine *jobEngine) watch(key jobKey) func() {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	entry, ok := engine.waiters[key]
	if !ok {
		entry = &waiter{changed: make(chan struct{})}
		engine.waiters[key] = entry
	}
	entry.watches++
	return func() {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		if entry.watches--; entry.watches == 0 {
			delete(engine.waiters, key)
		}
	}
}

// changed is a channel closed at key's next change; key is being watched.
func (engine *jobEngine) changed(key jobKey) <-chan struct{} {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return engine.waiters[key].changed
}

// notify wakes key's watchers, if any.
func (engine *jobEngine) notify(key jobKey) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if entry, ok := engine.waiters[key]; ok {
		close(entry.changed)
		entry.changed = make(chan struct{})
	}
}

// watched is how many jobs are watched (the tests' leak check).
func (engine *jobEngine) watched() int {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return len(engine.waiters)
}

// dropUpload deletes an upload's file and session; a failure is logged.
func (engine *jobEngine) dropUpload(ctx context.Context, id string) {
	if err := engine.files.Remove(id); err != nil {
		engine.log.Warn("toolkit upload: remove the file", "upload", id, "error", err.Error())
	}
	if err := engine.uploads.Delete(context.WithoutCancel(ctx), id); err != nil {
		engine.log.Warn("toolkit upload: delete the session", "upload", id, "error", err.Error())
	}
}

// failure is err as a job's record keeps it: its code and params, and the
// name of the sentinel it wraps.
func (engine *jobEngine) failure(err error) *JobError {
	jobError := &JobError{}
	if coded, ok := errcode.As(err); ok {
		jobError.Code, jobError.Params = coded.Code, maps.Clone(coded.Params)
	}
	if engine.names != nil {
		jobError.Sentinel = engine.names.Name(err)
	}
	return jobError
}

// rebuild is the error a stored failure describes, wrapping the same
// sentinel.
func (engine *jobEngine) rebuild(jobError *JobError) error {
	if jobError == nil {
		return errJobFailed
	}
	cause := errJobFailed
	if sentinel, ok := engine.sentinel(jobError.Sentinel); ok {
		cause = sentinel
	}
	if jobError.Code == "" {
		return cause
	}
	keys := slices.Sorted(maps.Keys(jobError.Params))
	parameters := make([]string, 0, 2*len(keys))
	for _, key := range keys {
		parameters = append(parameters, key, jobError.Params[key])
	}
	return errcode.Wrap(jobError.Code, cause, parameters...)
}

func (engine *jobEngine) sentinel(name string) (error, bool) {
	if engine.names == nil || name == "" {
		return nil, false
	}
	return engine.names.Sentinel(name) //nolint:wrapcheck // a sentinel, wrapped by rebuild
}

// busy is settings.provider_busy {id: kleia_toolkit} wrapping cause.
func busy(cause error) error {
	return errcode.Wrap(errcode.SettingsProviderBusy, cause, "id", ports.KleiaToolkit)
}

// tooLarge is document_analysis.too_large at limit bytes, in whole MiB.
func tooLarge(limit int64) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, ports.ErrDocumentUnreadable,
		"limit", strconv.FormatInt((limit+mebibyte-1)/mebibyte, 10), "unit", "mib")
}

// jobsFor is the gateway's job engine, or ErrNotConfigured for the document capability.
func (gateway *Gateway) jobsFor() (*jobEngine, error) {
	if gateway.engine == nil || len(gateway.engine.queues) == 0 {
		return nil, notConfigured(ports.CapabilityDocumentAnalysis)
	}
	return gateway.engine, nil
}
