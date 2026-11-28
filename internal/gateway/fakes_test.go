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

func (m *memJobs) Get(_ context.Context, owner gateway.Identity, id string) (gateway.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobKey(owner, id)]
	if !ok {
		return gateway.Job{}, gateway.ErrJobNotFound
	}
	return j, nil
}

func (m *memJobs) Put(_ context.Context, j gateway.Job, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.jobs[jobKey(j.Owner, j.ID)] = j
	m.ttl[jobKey(j.Owner, j.ID)] = ttl
	return nil
}

func (m *memJobs) Delete(_ context.Context, owner gateway.Identity, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.jobs, jobKey(owner, id))
	return nil
}

func (m *memJobs) Unfinished(context.Context) ([]gateway.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var out []gateway.Job
	for _, j := range m.jobs {
		if j.State == gateway.JobQueued || j.State == gateway.JobRunning {
			out = append(out, j)
		}
	}
	return out, nil
}

func (m *memJobs) job(id string) (gateway.Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobKey(gateway.DefaultIdentity, id)]
	return j, ok
}

type memEvents struct {
	mu     sync.Mutex
	n      int
	events map[string][]gateway.JobEvent
}

func (m *memEvents) Append(_ context.Context, owner gateway.Identity, id string, s gateway.JobState, _ time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.events == nil {
		m.events = map[string][]gateway.JobEvent{}
	}
	m.n++
	c := strconv.Itoa(m.n)
	m.events[jobKey(owner, id)] = append(m.events[jobKey(owner, id)], gateway.JobEvent{Cursor: c, State: s})
	return c, nil
}

func (m *memEvents) Read(_ context.Context, owner gateway.Identity, id, after string) ([]gateway.JobEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.events[jobKey(owner, id)]
	i := slices.IndexFunc(all, func(e gateway.JobEvent) bool { return e.Cursor == after })
	return slices.Clone(all[i+1:]), nil
}

func (m *memEvents) Delete(_ context.Context, owner gateway.Identity, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.events, jobKey(owner, id))
	return nil
}

type memUploads struct {
	mu      sync.Mutex
	uploads map[string]gateway.Upload
}

func (m *memUploads) Begin(_ context.Context, u gateway.Upload, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.uploads == nil {
		m.uploads = map[string]gateway.Upload{}
	}
	m.uploads[u.ID] = u
	return nil
}

func (m *memUploads) Get(_ context.Context, id string) (gateway.Upload, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.uploads[id]
	if !ok {
		return gateway.Upload{}, gateway.ErrUploadNotFound
	}
	return u, nil
}

func (m *memUploads) set(id string, f func(*gateway.Upload)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.uploads[id]
	if !ok {
		return gateway.ErrUploadNotFound
	}
	f(&u)
	m.uploads[id] = u
	return nil
}

func (m *memUploads) Confirm(_ context.Context, id string, offset int64, _ time.Duration) error {
	return m.set(id, func(u *gateway.Upload) { u.Offset = offset })
}

func (m *memUploads) MarkVerified(_ context.Context, id string) error {
	return m.set(id, func(u *gateway.Upload) { u.State = gateway.UploadVerified })
}

func (m *memUploads) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.uploads, id)
	return nil
}

func (m *memUploads) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.uploads)
}

type memFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (m *memFiles) Create(id string, size int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files == nil {
		m.files = map[string][]byte{}
	}
	m.files[id] = make([]byte, size)
	return nil
}

func (m *memFiles) WriteAt(id string, offset int64, p []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[id]
	if !ok {
		return errors.New("no file")
	}
	copy(f[offset:], p)
	return nil
}

func (m *memFiles) Read(id string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[id]
	if !ok {
		return nil, fmt.Errorf("no file %s", id)
	}
	return bytes.Clone(f), nil
}

func (m *memFiles) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, id)
	return nil
}

func (m *memFiles) List() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id := range m.files {
		ids = append(ids, id)
	}
	return ids, nil
}

func (m *memFiles) Usage() (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, f := range m.files {
		n += int64(len(f))
	}
	return n, nil
}

func (m *memFiles) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.files)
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

func (e *extractor) Extract(ctx context.Context, data []byte, _ string) (ports.ExtractedText, error) {
	e.calls <- data
	return e.answer(ctx, data)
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
