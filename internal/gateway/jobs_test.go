package gateway_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

var owner = gateway.WithIdentity(context.Background(), gateway.DefaultIdentity)

const (
	jobA = "0190a0b0-0000-7000-8000-00000000000a"
	jobB = "0190a0b0-0000-7000-8000-00000000000b"
	jobC = "0190a0b0-0000-7000-8000-00000000000c"
)

type rig struct {
	g       *gateway.Gateway
	jobs    *memJobs
	events  *memEvents
	uploads *memUploads
	files   *memFiles
	ticks   chan time.Time
	logs    *syncBuffer
	deps    gateway.Deps

	cancel context.CancelFunc
	done   chan error
	runErr error
}

// syncBuffer is a log sink the workers write to concurrently.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newRig(t *testing.T, l gateway.Limits, docs, books ports.TextExtractor) *rig {
	t.Helper()
	r := &rig{jobs: newMemJobs(), events: &memEvents{}, uploads: &memUploads{}, files: &memFiles{},
		ticks: make(chan time.Time), logs: &syncBuffer{}}
	r.deps = gateway.Deps{
		Upstreams: gateway.Upstreams{Documents: docs, Books: books},
		JobStore:  r.jobs, JobEvents: r.events, Uploads: r.uploads, UploadFiles: r.files, Errors: names{},
		Every:  func(time.Duration) (<-chan time.Time, func()) { return r.ticks, func() {} },
		Limits: l,
		Log:    slog.New(slog.NewTextHandler(r.logs, nil)),
	}
	r.g = gateway.New(r.deps)
	return r
}

// start runs the jobs until the test ends.
func (r *rig) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan error, 1)
	go func() { r.done <- r.g.Run(ctx) }()
	t.Cleanup(r.stop)
}

// stop stops the jobs and waits for them.
func (r *rig) stop() {
	if r.cancel != nil {
		r.cancel()
		r.runErr = <-r.done
		r.cancel = nil
	}
}

// upload uploads data whole and returns its id.
func (r *rig) upload(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	id, err := r.g.BeginUpload(owner, int64(len(data)), sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if u, err := r.g.AppendUpload(owner, id, 0, data); err != nil || u.State != gateway.UploadVerified {
		t.Fatalf("append: %+v, %v", u, err)
	}
	return id
}

// outcome watches the job to its end and returns the last update.
func (r *rig) outcome(t *testing.T, id string) gateway.Update {
	t.Helper()
	ctx, cancel := context.WithTimeout(owner, 5*time.Second)
	defer cancel()
	var last gateway.Update
	if err := r.g.Watch(ctx, id, "", func(u gateway.Update) error { last = u; return nil }); err != nil {
		t.Fatalf("watch: %v", err)
	}
	return last
}

func answering(text string) *extractor {
	return newExtractor(func(context.Context, []byte) (ports.ExtractedText, error) {
		return ports.ExtractedText{Text: text, Module: "upstream"}, nil
	})
}

// blocking answers once released, or when its context ends.
func blocking(release <-chan struct{}) *extractor {
	return newExtractor(func(ctx context.Context, _ []byte) (ports.ExtractedText, error) {
		select {
		case <-release:
			return ports.ExtractedText{Text: "late"}, nil
		case <-ctx.Done():
			return ports.ExtractedText{}, ctx.Err()
		}
	})
}

func isCode(err error, code errcode.Code) bool {
	c, ok := errcode.As(err)
	return ok && c.Code == code
}

func TestADocumentRunsThroughItsJob(t *testing.T) {
	docs := answering("the text")
	r := newRig(t, gateway.Limits{}, docs, nil)
	r.start(t)
	up := r.upload(t, []byte("a PDF"))
	job, err := r.g.SubmitDocument(owner, strings.ToUpper(jobA), up, "application/pdf")
	if err != nil || job.State != gateway.JobQueued || job.ID != jobA {
		t.Fatalf("submit: %+v, %v", job, err)
	}
	u := r.outcome(t, jobA)
	if u.Err != nil || u.Result == nil || u.Result.Text != "the text" || u.Result.Module != "" || u.State != gateway.JobSucceeded {
		t.Fatalf("outcome %+v", u)
	}
	if got := <-docs.calls; string(got) != "a PDF" {
		t.Errorf("the upstream read %q", got)
	}
	if r.files.count() != 0 || r.uploads.count() != 0 {
		t.Error("the upload outlived the run")
	}
	if err := r.g.Ack(owner, jobA); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.jobs.job(jobA); ok {
		t.Error("the acknowledged job is kept")
	}
	if err := r.g.Ack(owner, jobA); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("a second Ack: %v", err)
	}
	if caps := r.g.Info().Capabilities; len(caps) != 1 || caps[0] != ports.CapabilityDocumentAnalysis {
		t.Errorf("capabilities %v", caps)
	}
}

func TestBooksGoToTheirUpstream(t *testing.T) {
	docs, books := answering("doc"), answering("book")
	r := newRig(t, gateway.Limits{}, docs, books)
	r.start(t)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("epub")), "Application/EPUB+zip; x=1"); err != nil {
		t.Fatal(err)
	}
	if u := r.outcome(t, jobA); u.Result == nil || u.Result.Text != "book" {
		t.Fatalf("outcome %+v", u)
	}
	only := newRig(t, gateway.Limits{}, docs, nil)
	_, err := only.g.SubmitDocument(owner, jobA, only.upload(t, []byte("epub")), ports.EPUBMediaType)
	if !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no books upstream: %v", err)
	}
}

func TestUploadRules(t *testing.T) {
	r := newRig(t, gateway.Limits{DocumentBytes: 10, ChunkBytes: 4, BudgetBytes: 15}, answering(""), nil)
	data := []byte("0123456789")
	sum := sha256.Sum256(data)
	if _, err := r.g.BeginUpload(owner, 11, sum[:]); !isCode(err, errcode.DocumentAnalysisTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
	if _, err := r.g.BeginUpload(owner, 0, sum[:]); !errors.Is(err, gateway.ErrInvalidUpload) {
		t.Errorf("no size: %v", err)
	}
	if _, err := r.g.BeginUpload(context.Background(), 10, sum[:]); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	id, err := r.g.BeginUpload(owner, 10, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.BeginUpload(owner, 6, sum[:]); !isCode(err, errcode.SettingsProviderBusy) || !errors.Is(err, gateway.ErrUploadBudget) {
		t.Errorf("over the budget: %v", err)
	}
	if _, err := r.g.AppendUpload(owner, id, 0, data[:5]); !errors.Is(err, gateway.ErrChunkTooLarge) {
		t.Errorf("a chunk too large: %v", err)
	}
	if u, err := r.g.AppendUpload(owner, id, 4, data[4:8]); !errors.Is(err, gateway.ErrUploadOffset) || u.Offset != 0 {
		t.Errorf("past the offset: %+v, %v", u, err)
	}
	for _, off := range []int64{0, 4} {
		if _, err := r.g.AppendUpload(owner, id, off, data[off:off+4]); err != nil {
			t.Fatal(err)
		}
	}
	if u, err := r.g.AppendUpload(owner, id, 0, []byte("XXXX")); err != nil || u.Offset != 8 {
		t.Errorf("an old offset rewrote: %+v, %v", u, err)
	}
	if _, err := r.g.AppendUpload(owner, id, 8, []byte("890")); !errors.Is(err, gateway.ErrChunkTooLarge) {
		t.Errorf("past the size: %v", err)
	}
	other := gateway.WithIdentity(context.Background(), "other")
	if _, err := r.g.UploadStatus(other, id); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if _, err := r.g.AppendUpload(owner, id, 8, data[8:]); err != nil {
		t.Fatal(err)
	}
	if u, err := r.g.UploadStatus(owner, id); err != nil || u.State != gateway.UploadVerified || u.Offset != 10 {
		t.Errorf("status %+v, %v", u, err)
	}
	if u, err := r.g.AppendUpload(owner, id, 4, data[4:8]); err != nil || u.State != gateway.UploadVerified {
		t.Errorf("an Append after the end: %+v, %v", u, err)
	}
}

func TestAChecksumMismatchRemovesTheUpload(t *testing.T) {
	r := newRig(t, gateway.Limits{}, answering(""), nil)
	sum := sha256.Sum256([]byte("other"))
	id, err := r.g.BeginUpload(owner, 4, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.AppendUpload(owner, id, 0, []byte("data")); !errors.Is(err, gateway.ErrUploadChecksum) {
		t.Fatalf("mismatch: %v", err)
	}
	if r.files.count() != 0 || r.uploads.count() != 0 {
		t.Error("the corrupted upload is kept")
	}
}

func TestSubmitRules(t *testing.T) {
	docs := answering("text")
	r := newRig(t, gateway.Limits{}, docs, nil)
	up := r.upload(t, []byte("pdf"))
	if _, err := r.g.SubmitDocument(owner, "not-a-uuid", up, "application/pdf"); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("an invalid id: %v", err)
	}
	sum := sha256.Sum256([]byte("pdf"))
	partial, err := r.g.BeginUpload(owner, 3, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.SubmitDocument(owner, jobA, partial, "application/pdf"); !errors.Is(err, gateway.ErrUploadIncomplete) {
		t.Errorf("an incomplete upload: %v", err)
	}
	if _, err := r.g.SubmitDocument(owner, jobA, "nope", "application/pdf"); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("no upload: %v", err)
	}
	first, err := r.g.SubmitDocument(owner, jobA, up, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.g.SubmitDocument(owner, jobA, up, "application/pdf")
	if err != nil || again.State != first.State {
		t.Errorf("the same submit: %+v, %v", again, err)
	}
	if _, err := r.g.SubmitDocument(owner, jobA, partial, "application/pdf"); !errors.Is(err, gateway.ErrJobExists) {
		t.Errorf("another upload: %v", err)
	}
	r.start(t)
	if u := r.outcome(t, jobA); u.Result == nil {
		t.Fatalf("outcome %+v", u)
	}
	if len(docs.calls) != 1 {
		t.Errorf("the job ran %d times", len(docs.calls))
	}
}

func TestAFullQueueIsBusy(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	docs := blocking(release)
	r := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 1}}, docs, nil)
	r.start(t)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	<-docs.calls // A runs
	if _, err := r.g.SubmitDocument(owner, jobB, r.upload(t, []byte("b")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	_, err := r.g.SubmitDocument(owner, jobC, r.upload(t, []byte("c")), "application/pdf")
	if !isCode(err, errcode.SettingsProviderBusy) || !errors.Is(err, gateway.ErrQueueFull) {
		t.Fatalf("a full queue: %v", err)
	}
	if _, ok := r.jobs.job(jobC); ok {
		t.Error("a refused job is recorded")
	}
	if r.files.count() != 2 || r.uploads.count() != 2 {
		t.Errorf("the refused job's upload is kept: %d files, %d sessions", r.files.count(), r.uploads.count())
	}
	var progress gateway.Update
	ctx, cancel := context.WithCancel(owner)
	_ = r.g.Watch(ctx, jobB, "", func(u gateway.Update) error { progress = u; cancel(); return nil })
	if progress.State != gateway.JobQueued || progress.QueuePosition != 1 {
		t.Errorf("B's progress %+v", progress)
	}
}

func TestFailuresKeepTheirCodeAndSentinel(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(context.Context, []byte) (ports.ExtractedText, error)
		limits gateway.Limits
		check  func(gateway.Update) bool
	}{
		"a coded failure wrapping a sentinel": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, errcode.Wrap(errcode.DocumentAnalysisTooLarge, ports.ErrDocumentUnreadable, "limit", "5", "unit", "mib")
			},
			check: func(u gateway.Update) bool {
				c, ok := errcode.As(u.Err)
				return ok && c.Code == errcode.DocumentAnalysisTooLarge && c.Params["limit"] == "5" && errors.Is(u.Err, ports.ErrDocumentUnreadable)
			},
		},
		"a bare sentinel": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, ports.ErrDocumentUnreadable
			},
			check: func(u gateway.Update) bool {
				_, coded := errcode.As(u.Err)
				return !coded && errors.Is(u.Err, ports.ErrDocumentUnreadable)
			},
		},
		"an unknown failure": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, errors.New("boom")
			},
			check: func(u gateway.Update) bool { return u.Err != nil && !strings.Contains(u.Err.Error(), "boom") },
		},
		"no text": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{Pages: []string{"", ""}}, ports.ErrDocumentNoText
			},
			check: func(u gateway.Update) bool { return u.Err == nil && u.Result != nil && len(u.Result.Pages) == 2 },
		},
		"a result too large": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "t", Text: "0123456789"}}}, nil
			},
			limits: gateway.Limits{ResultBytes: 5},
			check:  func(u gateway.Update) bool { return isCode(u.Err, errcode.DocumentAnalysisTooLarge) },
		},
		"past the timeout": {
			answer: func(ctx context.Context, _ []byte) (ports.ExtractedText, error) {
				<-ctx.Done()
				return ports.ExtractedText{}, ctx.Err()
			},
			limits: gateway.Limits{Documents: gateway.Queue{Timeout: 10 * time.Millisecond}},
			check:  func(u gateway.Update) bool { return isCode(u.Err, errcode.SettingsProviderTimeout) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.limits, newExtractor(tc.answer), nil)
			r.start(t)
			if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("doc")), "application/pdf"); err != nil {
				t.Fatal(err)
			}
			if u := r.outcome(t, jobA); !tc.check(u) {
				t.Errorf("outcome %+v (%v)", u, u.Err)
			}
			if r.files.count() != 0 {
				t.Error("the upload outlived the run")
			}
		})
	}
}

func TestCancel(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	docs := blocking(release)
	r := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 4}}, docs, nil)
	r.start(t)
	for _, id := range []string{jobA, jobB} {
		if _, err := r.g.SubmitDocument(owner, id, r.upload(t, []byte(id)), "application/pdf"); err != nil {
			t.Fatal(err)
		}
	}
	<-docs.calls // A runs, B waits
	if err := r.g.Cancel(owner, jobB); err != nil {
		t.Fatal(err)
	}
	if u := r.outcome(t, jobB); !errors.Is(u.Err, context.Canceled) || u.State != gateway.JobCanceled {
		t.Errorf("B %+v", u)
	}
	if err := r.g.Cancel(owner, jobA); err != nil {
		t.Fatal(err)
	}
	if u := r.outcome(t, jobA); !errors.Is(u.Err, context.Canceled) {
		t.Errorf("A %+v", u)
	}
	if err := r.g.Cancel(owner, jobA); err != nil {
		t.Errorf("a finished job: %v", err)
	}
	if err := r.g.Cancel(gateway.WithIdentity(context.Background(), "other"), jobA); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if r.files.count() != 0 || r.uploads.count() != 0 {
		t.Error("a cancelled job's upload is kept")
	}
}

func TestAckRefusesAnUnfinishedJob(t *testing.T) {
	r := newRig(t, gateway.Limits{}, answering(""), nil)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Ack(owner, jobA); !errors.Is(err, gateway.ErrInvalidTransition) {
		t.Errorf("a queued job acknowledged: %v", err)
	}
	if !strings.Contains(r.logs.String(), "transition refused") {
		t.Errorf("the refusal is not logged: %s", r.logs.String())
	}
}

func TestARestartLosesTheJobsAndSubmitRequeuesThem(t *testing.T) {
	release := make(chan struct{})
	docs := blocking(release)
	r := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 4}}, docs, nil)
	r.start(t)
	upA, upB := r.upload(t, []byte("a")), r.upload(t, []byte("b"))
	for _, sub := range [][2]string{{jobA, upA}, {jobB, upB}} {
		if _, err := r.g.SubmitDocument(owner, sub[0], sub[1], "application/pdf"); err != nil {
			t.Fatal(err)
		}
	}
	<-docs.calls
	r.stop() // A was running, B queued
	if j, _ := r.jobs.job(jobA); j.State != gateway.JobRunning || r.files.count() != 2 {
		t.Fatalf("after the stop: %+v, %d files", j, r.files.count())
	}
	close(release)
	next := newRig(t, gateway.Limits{}, answering("again"), nil)
	next.jobs, next.events, next.uploads, next.files = r.jobs, r.events, r.uploads, r.files
	next.deps.JobStore, next.deps.JobEvents, next.deps.Uploads, next.deps.UploadFiles = r.jobs, r.events, r.uploads, r.files
	next.g = gateway.New(next.deps)
	next.start(t)
	for _, id := range []string{jobA, jobB} {
		if u := next.outcome(t, id); !errors.Is(u.Err, gateway.ErrJobLost) || u.State != gateway.JobLost {
			t.Fatalf("%s after the restart: %+v", id, u)
		}
	}
	if j, err := next.g.SubmitDocument(owner, jobA, upA, "application/pdf"); err != nil || j.State != gateway.JobQueued {
		t.Fatalf("requeue: %+v, %v", j, err)
	}
	if u := next.outcome(t, jobA); u.Result == nil || u.Result.Text != "again" {
		t.Errorf("the requeued job: %+v", u)
	}
	if err := next.g.Cancel(owner, jobB); err != nil {
		t.Errorf("cancel a lost job: %v", err)
	}
}

func TestARecoveryThatCannotReadFails(t *testing.T) {
	r := newRig(t, gateway.Limits{}, answering(""), nil)
	r.jobs.fail = errors.New("redis down")
	if err := r.g.Run(context.Background()); err == nil {
		t.Error("Run started without its jobs")
	}
}

func TestTheSweeperRemovesOrphans(t *testing.T) {
	r := newRig(t, gateway.Limits{}, answering(""), nil)
	kept := r.upload(t, []byte("kept"))
	_ = r.files.Create("0190a0b0-0000-7000-8000-0000000000ff", 3) // no session
	queued := r.upload(t, []byte("queued"))
	if _, err := r.g.SubmitDocument(owner, jobA, queued, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	_ = r.uploads.Delete(context.Background(), queued) // its session expired; its job is unfinished
	r.start(t)
	var ids []string
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if ids, _ = r.files.List(); len(ids) < 3 || time.Now().After(deadline) {
			break
		}
	}
	if len(ids) == 3 {
		t.Fatalf("nothing swept: %v", ids)
	}
	for _, id := range ids {
		if id != kept && id != queued {
			t.Errorf("the orphan %s is kept", id)
		}
	}
	r.ticks <- time.Now() // a second sweep, on the ticker
}

func TestWatch(t *testing.T) {
	release := make(chan struct{})
	docs := blocking(release)
	r := newRig(t, gateway.Limits{Keepalive: 20 * time.Millisecond}, docs, nil)
	r.start(t)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	<-docs.calls
	var updates []gateway.Update
	ctx, cancel := context.WithCancel(owner)
	_ = r.g.Watch(ctx, jobA, "", func(u gateway.Update) error {
		updates = append(updates, u)
		if len(updates) == 3 {
			cancel()
		}
		return nil
	})
	if len(updates) != 3 || updates[0].State != gateway.JobRunning || updates[2].Cursor != updates[0].Cursor {
		t.Fatalf("the current state then keepalives: %+v", updates)
	}
	close(release)
	var after []gateway.Update
	_ = r.g.Watch(owner, jobA, updates[0].Cursor, func(u gateway.Update) error { after = append(after, u); return nil })
	if len(after) != 1 || after[0].Result == nil || after[0].Cursor == updates[0].Cursor {
		t.Errorf("after the cursor: %+v", after)
	}
	if err := r.g.Watch(owner, "bad", "", func(gateway.Update) error { return nil }); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("an invalid id: %v", err)
	}
	if err := r.g.Watch(owner, jobB, "", func(gateway.Update) error { return nil }); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("no job: %v", err)
	}
}

func TestNoDocumentCapabilityWithoutStores(t *testing.T) {
	g := gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Documents: answering("")}})
	if _, err := g.BeginUpload(owner, 1, make([]byte, 32)); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("begin: %v", err)
	}
	for name, err := range map[string]error{
		"append": func() error { _, err := g.AppendUpload(owner, "x", 0, nil); return err }(),
		"status": func() error { _, err := g.UploadStatus(owner, "x"); return err }(),
		"submit": func() error { _, err := g.SubmitDocument(owner, jobA, "x", "application/pdf"); return err }(),
		"watch":  g.Watch(owner, jobA, "", nil),
		"cancel": g.Cancel(owner, jobA),
		"ack":    g.Ack(owner, jobA),
	} {
		if !errors.Is(err, gateway.ErrNotConfigured) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.Run(ctx); err != nil {
		t.Errorf("Run with no jobs: %v", err)
	}
}

// The logs carry ids, sizes, durations, codes and identity: never the
// document, its text, its media type nor a file name.
func TestTheLogsCarryNoContent(t *testing.T) {
	const secret = "CONFIDENTIAL-quarterly-figures"
	docs := newExtractor(func(context.Context, []byte) (ports.ExtractedText, error) {
		return ports.ExtractedText{Text: secret}, nil
	})
	failing := newExtractor(func(context.Context, []byte) (ports.ExtractedText, error) {
		return ports.ExtractedText{}, errors.New(secret)
	})
	r := newRig(t, gateway.Limits{}, docs, failing)
	r.start(t)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte(secret)), "application/pdf; name="+secret); err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.SubmitDocument(owner, jobB, r.upload(t, []byte(secret)), ports.EPUBMediaType); err != nil {
		t.Fatal(err)
	}
	r.outcome(t, jobA)
	r.outcome(t, jobB)
	r.stop() // the workers log a change just after recording it
	logs := r.logs.String()
	if strings.Contains(logs, secret) || strings.Contains(logs, "application/pdf") {
		t.Errorf("the logs carry content: %s", logs)
	}
	for _, want := range []string{"job=" + jobA, "identity=default", "size=", "duration_ms=", "to=succeeded", "to=failed"} {
		if !strings.Contains(logs, want) {
			t.Errorf("the logs lack %q: %s", want, logs)
		}
	}
}

func TestParseJobID(t *testing.T) {
	for _, ok := range []string{jobA, "0190A0B0-0000-7000-8000-00000000000A"} {
		if got, err := gateway.ParseJobID(ok); err != nil || got != jobA {
			t.Errorf("%q: %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "0190a0b0000070008000000000000000000a", "0190a0b0-0000-7000-8000-00000000000g", "0190a0b0-0000-7000-8000_00000000000a", "../../etc/passwd"} {
		if _, err := gateway.ParseJobID(bad); !errors.Is(err, gateway.ErrInvalidJobID) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDefaultLimits(t *testing.T) {
	l := gateway.DefaultLimits()
	if l.DocumentBytes != 100<<20 || l.ChunkBytes != 8<<20 || l.Documents.Workers != 1 || l.Books.Workers != 2 ||
		l.Documents.Size != 16 || l.Documents.Timeout != 300*time.Second || l.Keepalive != 30*time.Second || l.Sweep != 5*time.Minute {
		t.Errorf("defaults %+v", l)
	}
	if !gateway.JobCanceled.Terminal() || gateway.JobLost.Terminal() || gateway.JobRunning.Terminal() {
		t.Error("terminal states")
	}
}

// A watch leaves nothing behind once it returns, whatever ended it: an
// outcome, a job not found, an invalid id, its context.
func TestAWatchLeavesNoWaiter(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := newRig(t, gateway.Limits{}, blocking(release), answering("x"))
	r.start(t)
	if _, err := r.g.SubmitDocument(owner, jobA, r.upload(t, []byte("a")), ports.EPUBMediaType); err != nil {
		t.Fatal(err)
	}
	r.outcome(t, jobA) // succeeded
	_ = r.g.Watch(owner, jobB, "", func(gateway.Update) error { return nil })
	_ = r.g.Watch(owner, "bad", "", func(gateway.Update) error { return nil })
	if _, err := r.g.SubmitDocument(owner, jobC, r.upload(t, []byte("c")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(owner)
	_ = r.g.Watch(ctx, jobC, "", func(gateway.Update) error { cancel(); return nil }) // running, then given up
	if _, err := r.g.SubmitDocument(owner, jobB, r.upload(t, []byte("b")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Cancel(owner, jobB); err != nil {
		t.Fatal(err)
	}
	r.outcome(t, jobB) // canceled, never acknowledged
	if n := gateway.Watched(r.g); n != 0 {
		t.Errorf("%d jobs still watched", n)
	}
}

func TestAbortUpload(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := newRig(t, gateway.Limits{}, blocking(release), nil)
	r.start(t)
	given := r.upload(t, []byte("given up"))
	if err := r.g.AbortUpload(gateway.WithIdentity(context.Background(), "other"), given); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if err := r.g.AbortUpload(owner, given); err != nil {
		t.Fatal(err)
	}
	if r.files.count() != 0 || r.uploads.count() != 0 {
		t.Error("the aborted upload is kept")
	}
	if err := r.g.AbortUpload(owner, given); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("a second abort: %v", err)
	}
	used := r.upload(t, []byte("used"))
	if _, err := r.g.SubmitDocument(owner, jobA, used, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := r.g.AbortUpload(owner, used); err != nil {
		t.Fatal(err)
	}
	if r.files.count() != 1 {
		t.Error("the upload of a submitted job was aborted")
	}
	if err := gateway.New(gateway.Deps{}).AbortUpload(owner, used); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no jobs: %v", err)
	}
}
