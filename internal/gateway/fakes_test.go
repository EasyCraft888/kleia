package gateway_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// In-memory doubles of the gateway's job ports. The Redis adapter runs its
// own conformance tables (internal/adapters/redis); the core's tests need
// only the contracts.

type memJobs struct {
	mu   sync.Mutex
	jobs map[string]gateway.Job
	ttl  map[string]time.Duration
	fail error
}

func newMemJobs() *memJobs {
	return &memJobs{jobs: map[string]gateway.Job{}, ttl: map[string]time.Duration{}}
}

func jobKey(owner gateway.Identity, id string) string { return string(owner) + "/" + id }

func (fake *memJobs) Get(_ context.Context, owner gateway.Identity, id string) (gateway.Job, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	job, ok := fake.jobs[jobKey(owner, id)]
	if !ok {
		return gateway.Job{}, gateway.ErrJobNotFound
	}
	return job, nil
}

func (fake *memJobs) Put(_ context.Context, job gateway.Job, ttl time.Duration) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.fail != nil {
		return fake.fail
	}
	fake.jobs[jobKey(job.Owner, job.ID)] = job
	fake.ttl[jobKey(job.Owner, job.ID)] = ttl
	return nil
}

func (fake *memJobs) Delete(_ context.Context, owner gateway.Identity, id string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	delete(fake.jobs, jobKey(owner, id))
	return nil
}

func (fake *memJobs) Unfinished(context.Context) ([]gateway.Job, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.fail != nil {
		return nil, fake.fail
	}
	var out []gateway.Job
	for _, job := range fake.jobs {
		if job.State == gateway.JobQueued || job.State == gateway.JobRunning {
			out = append(out, job)
		}
	}
	return out, nil
}

func (fake *memJobs) job(id string) (gateway.Job, bool) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	job, ok := fake.jobs[jobKey(gateway.DefaultIdentity, id)]
	return job, ok
}

type memEvents struct {
	mu       sync.Mutex
	appended int
	events   map[string][]gateway.JobEvent
}

func (fake *memEvents) Append(_ context.Context, owner gateway.Identity, id string, state gateway.JobState, _ time.Duration) (string, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.events == nil {
		fake.events = map[string][]gateway.JobEvent{}
	}
	fake.appended++
	cursor := strconv.Itoa(fake.appended)
	fake.events[jobKey(owner, id)] = append(fake.events[jobKey(owner, id)], gateway.JobEvent{Cursor: cursor, State: state})
	return cursor, nil
}

func (fake *memEvents) Read(_ context.Context, owner gateway.Identity, id, after string) ([]gateway.JobEvent, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	all := fake.events[jobKey(owner, id)]
	i := slices.IndexFunc(all, func(event gateway.JobEvent) bool { return event.Cursor == after })
	return slices.Clone(all[i+1:]), nil
}

func (fake *memEvents) Delete(_ context.Context, owner gateway.Identity, id string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	delete(fake.events, jobKey(owner, id))
	return nil
}

type memUploads struct {
	mu      sync.Mutex
	uploads map[string]gateway.Upload
}

func (fake *memUploads) Begin(_ context.Context, upload gateway.Upload, _ time.Duration) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.uploads == nil {
		fake.uploads = map[string]gateway.Upload{}
	}
	fake.uploads[upload.ID] = upload
	return nil
}

func (fake *memUploads) Get(_ context.Context, id string) (gateway.Upload, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	upload, ok := fake.uploads[id]
	if !ok {
		return gateway.Upload{}, gateway.ErrUploadNotFound
	}
	return upload, nil
}

func (fake *memUploads) set(id string, mutate func(*gateway.Upload)) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	upload, ok := fake.uploads[id]
	if !ok {
		return gateway.ErrUploadNotFound
	}
	mutate(&upload)
	fake.uploads[id] = upload
	return nil
}

func (fake *memUploads) Confirm(_ context.Context, id string, offset int64, _ time.Duration) error {
	return fake.set(id, func(upload *gateway.Upload) { upload.Offset = offset })
}

func (fake *memUploads) MarkVerified(_ context.Context, id string) error {
	return fake.set(id, func(upload *gateway.Upload) { upload.State = gateway.UploadVerified })
}

func (fake *memUploads) Delete(_ context.Context, id string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	delete(fake.uploads, id)
	return nil
}

func (fake *memUploads) count() int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return len(fake.uploads)
}

type memFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (fake *memFiles) Create(id string, size int64) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.files == nil {
		fake.files = map[string][]byte{}
	}
	fake.files[id] = make([]byte, size)
	return nil
}

func (fake *memFiles) WriteAt(id string, offset int64, data []byte) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	content, ok := fake.files[id]
	if !ok {
		return errors.New("no file")
	}
	copy(content[offset:], data)
	return nil
}

func (fake *memFiles) Read(id string) ([]byte, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	content, ok := fake.files[id]
	if !ok {
		return nil, fmt.Errorf("no file %s", id)
	}
	return bytes.Clone(content), nil
}

func (fake *memFiles) Remove(id string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	delete(fake.files, id)
	return nil
}

func (fake *memFiles) List() ([]string, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var ids []string
	for id := range fake.files {
		ids = append(ids, id)
	}
	return ids, nil
}

func (fake *memFiles) Usage() (int64, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var total int64
	for _, content := range fake.files {
		total += int64(len(content))
	}
	return total, nil
}

func (fake *memFiles) count() int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return len(fake.files)
}

// extractor is an upstream whose answer the test sets: answer runs on
// each call, after the call is announced on calls.
type extractor struct {
	calls  chan []byte
	answer func(ctx context.Context, data []byte) (ports.ExtractedText, error)
}

func newExtractor(answer func(ctx context.Context, data []byte) (ports.ExtractedText, error)) *extractor {
	return &extractor{calls: make(chan []byte, 16), answer: answer}
}

func (fake *extractor) Extract(ctx context.Context, data []byte, _ string) (ports.ExtractedText, error) {
	fake.calls <- data
	return fake.answer(ctx, data)
}

// names is a tiny sentinel registry.
type names struct{}

func (names) Name(err error) string {
	if errors.Is(err, ports.ErrDocumentUnreadable) {
		return "document.unreadable"
	}
	return ""
}

func (names) Sentinel(name string) (error, bool) {
	if name == "document.unreadable" {
		return ports.ErrDocumentUnreadable, true
	}
	return nil, false
}
