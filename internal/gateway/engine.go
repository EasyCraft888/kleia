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

// jobs runs the documents' uploads and jobs: the state machine over the
// JobStore, one queue per upstream and their workers.
type jobs struct {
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

	// upMu serializes the budget check and Create, the Appends and the
	// sweep: no file is swept between its Create and its session.
	upMu sync.Mutex
	// subMu serializes Submit: a job id is created once.
	subMu sync.Mutex
	// stateMu serializes the read-modify-write of a job's record.
	stateMu sync.Mutex

	mu      sync.Mutex
	running map[jobKey]context.CancelFunc
	// waiters are the jobs being watched: the channel closed at each one's
	// next change, and how many watches hold it. A job no one watches has
	// no entry.
	waiters map[jobKey]*waiter
}

// newJobs is the jobs of d; nil when d lacks one of the four stores.
func newJobs(d Deps) *jobs {
	if d.JobStore == nil || d.JobEvents == nil || d.Uploads == nil || d.UploadFiles == nil {
		return nil
	}
	j := &jobs{
		store: d.JobStore, events: d.JobEvents, uploads: d.Uploads, files: d.UploadFiles, names: d.Errors,
		now: d.Now, newID: d.NewID, every: d.Every, limits: d.Limits.withDefaults(), log: d.Log,
		queues: map[string]*queue{}, running: map[jobKey]context.CancelFunc{}, waiters: map[jobKey]*waiter{},
	}
	if j.now == nil {
		j.now = time.Now
	}
	if j.newID == nil {
		j.newID = newUUID
	}
	if j.every == nil {
		j.every = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	if j.log == nil {
		j.log = slog.Default()
	}
	if d.Upstreams.Documents != nil {
		j.queues[upstreamDocling] = newQueue(upstreamDocling, d.Upstreams.Documents, j.limits.Documents)
	}
	if d.Upstreams.Books != nil {
		j.queues[upstreamPandoc] = newQueue(upstreamPandoc, d.Upstreams.Books, j.limits.Books)
	}
	if d.Upstreams.Transcriber != nil {
		j.queues[upstreamSpeaches] = newTranscriptionQueue(d.Upstreams.Transcriber, j.limits.Transcriptions)
	}
	return j
}

// ownerOf is the caller's identity, which the server's interceptor set.
func ownerOf(ctx context.Context) (Identity, error) {
	id, ok := IdentityFrom(ctx)
	if !ok || id == "" {
		return "", fmt.Errorf("gateway: no identity: %w", ErrUnauthenticated)
	}
	return id, nil
}

// ttlOf is how long a record in state s is kept.
func ttlOf(s JobState) time.Duration {
	if s.Terminal() || s == JobLost {
		return resultTTL
	}
	return activeTTL
}

// record writes j and appends its state to its events, then wakes its
// watchers. Called under stateMu.
func (j *jobs) record(ctx context.Context, job Job) error {
	ttl := ttlOf(job.State)
	if err := j.store.Put(ctx, job, ttl); err != nil {
		return fmt.Errorf("gateway: save the job: %w", err)
	}
	if _, err := j.events.Append(ctx, job.Owner, job.ID, job.State, ttl); err != nil {
		return fmt.Errorf("gateway: record the job's event: %w", err)
	}
	j.notify(jobKey{job.Owner, job.ID})
	return nil
}

// change moves the job k to the state to, through the state machine,
// mutate filling the fields that go with it. A change the state machine
// refuses is ErrInvalidTransition, logged.
func (j *jobs) change(ctx context.Context, k jobKey, to JobState, mutate func(*Job)) (Job, error) {
	j.stateMu.Lock()
	defer j.stateMu.Unlock()
	job, err := j.store.Get(ctx, k.owner, k.id)
	if err != nil {
		return Job{}, fmt.Errorf("gateway: read the job: %w", err)
	}
	from := job.State
	if err := transition(from, to); err != nil {
		j.log.Warn("toolkit job: transition refused", "job", k.id, "identity", string(k.owner), "from", string(from), "to", string(to))
		return job, err
	}
	job.State = to
	if mutate != nil {
		mutate(&job)
	}
	if err := j.record(ctx, job); err != nil {
		return job, err
	}
	j.log.Info("toolkit job", "job", k.id, "identity", string(k.owner), "upstream", job.Upstream,
		"from", string(from), "to", string(to))
	return job, nil
}

// waiter is the wake-up of a watched job.
type waiter struct {
	changed chan struct{}
	watches int
}

// watch registers a watch of k and returns its end, which drops k's entry
// with its last watch.
func (j *jobs) watch(k jobKey) func() {
	j.mu.Lock()
	defer j.mu.Unlock()
	w, ok := j.waiters[k]
	if !ok {
		w = &waiter{changed: make(chan struct{})}
		j.waiters[k] = w
	}
	w.watches++
	return func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if w.watches--; w.watches == 0 {
			delete(j.waiters, k)
		}
	}
}

// changed is a channel closed at k's next change; k is being watched.
func (j *jobs) changed(k jobKey) <-chan struct{} {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.waiters[k].changed
}

// notify wakes k's watchers, if any.
func (j *jobs) notify(k jobKey) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if w, ok := j.waiters[k]; ok {
		close(w.changed)
		w.changed = make(chan struct{})
	}
}

// watched is how many jobs are watched (the tests' leak check).
func (j *jobs) watched() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.waiters)
}

// dropUpload deletes an upload's file and session; a failure is logged.
func (j *jobs) dropUpload(ctx context.Context, id string) {
	if err := j.files.Remove(id); err != nil {
		j.log.Warn("toolkit upload: remove the file", "upload", id, "error", err.Error())
	}
	if err := j.uploads.Delete(context.WithoutCancel(ctx), id); err != nil {
		j.log.Warn("toolkit upload: delete the session", "upload", id, "error", err.Error())
	}
}

// failure is err as a job's record keeps it: its code and params, and the
// name of the sentinel it wraps.
func (j *jobs) failure(err error) *JobError {
	e := &JobError{}
	if coded, ok := errcode.As(err); ok {
		e.Code, e.Params = coded.Code, maps.Clone(coded.Params)
	}
	if j.names != nil {
		e.Sentinel = j.names.Name(err)
	}
	return e
}

// rebuild is the error a stored failure describes, wrapping the same
// sentinel.
func (j *jobs) rebuild(e *JobError) error {
	if e == nil {
		return errJobFailed
	}
	cause := errJobFailed
	if s, ok := j.sentinel(e.Sentinel); ok {
		cause = s
	}
	if e.Code == "" {
		return cause
	}
	keys := slices.Sorted(maps.Keys(e.Params))
	params := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		params = append(params, k, e.Params[k])
	}
	return errcode.Wrap(e.Code, cause, params...)
}

func (j *jobs) sentinel(name string) (error, bool) {
	if j.names == nil || name == "" {
		return nil, false
	}
	return j.names.Sentinel(name) //nolint:wrapcheck // a sentinel, wrapped by rebuild
}

// busy is settings.provider_busy {id: kleia_toolkit} wrapping cause.
func busy(cause error) error {
	return errcode.Wrap(errcode.SettingsProviderBusy, cause, "id", ports.KleiaToolkit)
}

// tooLarge is document_analysis.too_large at limit bytes, in whole MiB.
func tooLarge(limit int64) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, ports.ErrDocumentUnreadable,
		"limit", strconv.FormatInt((limit+mib-1)/mib, 10), "unit", "mib")
}

// jobsFor is g's jobs, or ErrNotConfigured for the document capability.
func (g *Gateway) jobsFor() (*jobs, error) {
	if g.jobs == nil || len(g.jobs.queues) == 0 {
		return nil, notConfigured(ports.CapabilityDocumentAnalysis)
	}
	return g.jobs, nil
}
