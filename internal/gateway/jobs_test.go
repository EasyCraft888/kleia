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
	gateway      *gateway.Gateway
	jobs         *memJobs
	events       *memEvents
	uploads      *memUploads
	files        *memFiles
	ticks        chan time.Time
	logs         *syncBuffer
	dependencies gateway.Dependencies

	cancel context.CancelFunc
	done   chan error
	runErr error
}

// syncBuffer is a log sink the workers write to concurrently.
type syncBuffer struct {
	mu       sync.Mutex
	contents bytes.Buffer
}

func (buffer *syncBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.contents.Write(data)
}

func (buffer *syncBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.contents.String()
}

func newRig(t *testing.T, limits gateway.Limits, documents, books ports.TextExtractor) *rig {
	t.Helper()
	rig := &rig{jobs: newMemJobs(), events: &memEvents{}, uploads: &memUploads{}, files: &memFiles{},
		ticks: make(chan time.Time), logs: &syncBuffer{}}
	rig.dependencies = gateway.Dependencies{
		Upstreams: gateway.Upstreams{Documents: documents, Books: books},
		JobStore:  rig.jobs, JobEvents: rig.events, Uploads: rig.uploads, UploadFiles: rig.files, Errors: names{},
		Every:  func(time.Duration) (<-chan time.Time, func()) { return rig.ticks, func() {} },
		Limits: limits,
		Log:    slog.New(slog.NewTextHandler(rig.logs, nil)),
	}
	rig.gateway = gateway.New(rig.dependencies)
	return rig
}

// start runs the jobs until the test ends.
func (rig *rig) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	rig.cancel, rig.done = cancel, make(chan error, 1)
	go func() { rig.done <- rig.gateway.Run(ctx) }()
	t.Cleanup(rig.stop)
}

// stop stops the jobs and waits for them.
func (rig *rig) stop() {
	if rig.cancel != nil {
		rig.cancel()
		rig.runErr = <-rig.done
		rig.cancel = nil
	}
}

// upload uploads data whole and returns its id.
func (rig *rig) upload(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	id, err := rig.gateway.BeginUpload(owner, int64(len(data)), sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if upload, err := rig.gateway.AppendUpload(owner, id, 0, data); err != nil || upload.State != gateway.UploadVerified {
		t.Fatalf("append: %+v, %v", upload, err)
	}
	return id
}

// outcome watches the job to its end and returns the last update.
func (rig *rig) outcome(t *testing.T, id string) gateway.Update {
	t.Helper()
	ctx, cancel := context.WithTimeout(owner, 5*time.Second)
	defer cancel()
	var last gateway.Update
	if err := rig.gateway.Watch(ctx, id, "", func(update gateway.Update) error { last = update; return nil }); err != nil {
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
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}

func TestADocumentRunsThroughItsJob(t *testing.T) {
	documents := answering("the text")
	rig := newRig(t, gateway.Limits{}, documents, nil)
	rig.start(t)
	uploadID := rig.upload(t, []byte("a PDF"))
	job, err := rig.gateway.SubmitDocument(owner, strings.ToUpper(jobA), uploadID, "application/pdf")
	if err != nil || job.State != gateway.JobQueued || job.ID != jobA {
		t.Fatalf("submit: %+v, %v", job, err)
	}
	update := rig.outcome(t, jobA)
	if update.Error != nil || update.Result == nil || update.Result.Text != "the text" || update.Result.Module != "" || update.State != gateway.JobSucceeded {
		t.Fatalf("outcome %+v", update)
	}
	if got := <-documents.calls; string(got) != "a PDF" {
		t.Errorf("the upstream read %q", got)
	}
	if rig.files.count() != 0 || rig.uploads.count() != 0 {
		t.Error("the upload outlived the run")
	}
	if err := rig.gateway.Acknowledge(owner, jobA); err != nil {
		t.Fatal(err)
	}
	if _, ok := rig.jobs.job(jobA); ok {
		t.Error("the acknowledged job is kept")
	}
	if err := rig.gateway.Acknowledge(owner, jobA); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("a second Ack: %v", err)
	}
	if capabilities := rig.gateway.Info().Capabilities; len(capabilities) != 1 || capabilities[0] != ports.CapabilityDocumentAnalysis {
		t.Errorf("capabilities %v", capabilities)
	}
}

func TestBooksGoToTheirUpstream(t *testing.T) {
	documents, books := answering("doc"), answering("book")
	rig := newRig(t, gateway.Limits{}, documents, books)
	rig.start(t)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("epub")), "Application/EPUB+zip; x=1"); err != nil {
		t.Fatal(err)
	}
	if update := rig.outcome(t, jobA); update.Result == nil || update.Result.Text != "book" {
		t.Fatalf("outcome %+v", update)
	}
	only := newRig(t, gateway.Limits{}, documents, nil)
	_, err := only.gateway.SubmitDocument(owner, jobA, only.upload(t, []byte("epub")), ports.EPUBMediaType)
	if !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no books upstream: %v", err)
	}
}

func TestUploadRules(t *testing.T) {
	rig := newRig(t, gateway.Limits{DocumentBytes: 10, ChunkBytes: 4, BudgetBytes: 15}, answering(""), nil)
	data := []byte("0123456789")
	sum := sha256.Sum256(data)
	if _, err := rig.gateway.BeginUpload(owner, 11, sum[:]); !isCode(err, errcode.DocumentAnalysisTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
	if _, err := rig.gateway.BeginUpload(owner, 0, sum[:]); !errors.Is(err, gateway.ErrInvalidUpload) {
		t.Errorf("no size: %v", err)
	}
	if _, err := rig.gateway.BeginUpload(context.Background(), 10, sum[:]); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	id, err := rig.gateway.BeginUpload(owner, 10, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.gateway.BeginUpload(owner, 6, sum[:]); !isCode(err, errcode.SettingsProviderBusy) || !errors.Is(err, gateway.ErrUploadBudget) {
		t.Errorf("over the budget: %v", err)
	}
	if _, err := rig.gateway.AppendUpload(owner, id, 0, data[:5]); !errors.Is(err, gateway.ErrChunkTooLarge) {
		t.Errorf("a chunk too large: %v", err)
	}
	if upload, err := rig.gateway.AppendUpload(owner, id, 4, data[4:8]); !errors.Is(err, gateway.ErrUploadOffset) || upload.Offset != 0 {
		t.Errorf("past the offset: %+v, %v", upload, err)
	}
	for _, offset := range []int64{0, 4} {
		if _, err := rig.gateway.AppendUpload(owner, id, offset, data[offset:offset+4]); err != nil {
			t.Fatal(err)
		}
	}
	if upload, err := rig.gateway.AppendUpload(owner, id, 0, []byte("XXXX")); err != nil || upload.Offset != 8 {
		t.Errorf("an old offset rewrote: %+v, %v", upload, err)
	}
	if _, err := rig.gateway.AppendUpload(owner, id, 8, []byte("890")); !errors.Is(err, gateway.ErrChunkTooLarge) {
		t.Errorf("past the size: %v", err)
	}
	other := gateway.WithIdentity(context.Background(), "other")
	if _, err := rig.gateway.UploadStatus(other, id); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if _, err := rig.gateway.AppendUpload(owner, id, 8, data[8:]); err != nil {
		t.Fatal(err)
	}
	if upload, err := rig.gateway.UploadStatus(owner, id); err != nil || upload.State != gateway.UploadVerified || upload.Offset != 10 {
		t.Errorf("status %+v, %v", upload, err)
	}
	if upload, err := rig.gateway.AppendUpload(owner, id, 4, data[4:8]); err != nil || upload.State != gateway.UploadVerified {
		t.Errorf("an Append after the end: %+v, %v", upload, err)
	}
}

func TestAChecksumMismatchRemovesTheUpload(t *testing.T) {
	rig := newRig(t, gateway.Limits{}, answering(""), nil)
	sum := sha256.Sum256([]byte("other"))
	id, err := rig.gateway.BeginUpload(owner, 4, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.gateway.AppendUpload(owner, id, 0, []byte("data")); !errors.Is(err, gateway.ErrUploadChecksum) {
		t.Fatalf("mismatch: %v", err)
	}
	if rig.files.count() != 0 || rig.uploads.count() != 0 {
		t.Error("the corrupted upload is kept")
	}
}

func TestSubmitRules(t *testing.T) {
	documents := answering("text")
	rig := newRig(t, gateway.Limits{}, documents, nil)
	uploadID := rig.upload(t, []byte("pdf"))
	if _, err := rig.gateway.SubmitDocument(owner, "not-a-uuid", uploadID, "application/pdf"); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("an invalid id: %v", err)
	}
	sum := sha256.Sum256([]byte("pdf"))
	partial, err := rig.gateway.BeginUpload(owner, 3, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.gateway.SubmitDocument(owner, jobA, partial, "application/pdf"); !errors.Is(err, gateway.ErrUploadIncomplete) {
		t.Errorf("an incomplete upload: %v", err)
	}
	if _, err := rig.gateway.SubmitDocument(owner, jobA, "nope", "application/pdf"); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("no upload: %v", err)
	}
	first, err := rig.gateway.SubmitDocument(owner, jobA, uploadID, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	again, err := rig.gateway.SubmitDocument(owner, jobA, uploadID, "application/pdf")
	if err != nil || again.State != first.State {
		t.Errorf("the same submit: %+v, %v", again, err)
	}
	if _, err := rig.gateway.SubmitDocument(owner, jobA, partial, "application/pdf"); !errors.Is(err, gateway.ErrJobExists) {
		t.Errorf("another upload: %v", err)
	}
	rig.start(t)
	if update := rig.outcome(t, jobA); update.Result == nil {
		t.Fatalf("outcome %+v", update)
	}
	if len(documents.calls) != 1 {
		t.Errorf("the job ran %d times", len(documents.calls))
	}
}

func TestAFullQueueIsBusy(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	documents := blocking(release)
	rig := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 1}}, documents, nil)
	rig.start(t)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	<-documents.calls // A runs
	if _, err := rig.gateway.SubmitDocument(owner, jobB, rig.upload(t, []byte("b")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	_, err := rig.gateway.SubmitDocument(owner, jobC, rig.upload(t, []byte("c")), "application/pdf")
	if !isCode(err, errcode.SettingsProviderBusy) || !errors.Is(err, gateway.ErrQueueFull) {
		t.Fatalf("a full queue: %v", err)
	}
	if _, ok := rig.jobs.job(jobC); ok {
		t.Error("a refused job is recorded")
	}
	if rig.files.count() != 2 || rig.uploads.count() != 2 {
		t.Errorf("the refused job's upload is kept: %d files, %d sessions", rig.files.count(), rig.uploads.count())
	}
	var progress gateway.Update
	ctx, cancel := context.WithCancel(owner)
	_ = rig.gateway.Watch(ctx, jobB, "", func(update gateway.Update) error { progress = update; cancel(); return nil })
	if progress.State != gateway.JobQueued || progress.QueuePosition != 1 {
		t.Errorf("B's progress %+v", progress)
	}
}

func TestFailuresKeepTheirCodeAndSentinel(t *testing.T) {
	for name, testCase := range map[string]struct {
		answer func(context.Context, []byte) (ports.ExtractedText, error)
		limits gateway.Limits
		check  func(gateway.Update) bool
	}{
		"a coded failure wrapping a sentinel": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, errcode.Wrap(errcode.DocumentAnalysisTooLarge, ports.ErrDocumentUnreadable, "limit", "5", "unit", "mib")
			},
			check: func(update gateway.Update) bool {
				coded, ok := errcode.As(update.Error)
				return ok && coded.Code == errcode.DocumentAnalysisTooLarge && coded.Params["limit"] == "5" && errors.Is(update.Error, ports.ErrDocumentUnreadable)
			},
		},
		"a bare sentinel": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, ports.ErrDocumentUnreadable
			},
			check: func(update gateway.Update) bool {
				_, coded := errcode.As(update.Error)
				return !coded && errors.Is(update.Error, ports.ErrDocumentUnreadable)
			},
		},
		"an unknown failure": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{}, errors.New("boom")
			},
			check: func(update gateway.Update) bool {
				return update.Error != nil && !strings.Contains(update.Error.Error(), "boom")
			},
		},
		"no text": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{Pages: []string{"", ""}}, ports.ErrDocumentNoText
			},
			check: func(update gateway.Update) bool {
				return update.Error == nil && update.Result != nil && len(update.Result.Pages) == 2
			},
		},
		"a result too large": {
			answer: func(context.Context, []byte) (ports.ExtractedText, error) {
				return ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "t", Text: "0123456789"}}}, nil
			},
			limits: gateway.Limits{ResultBytes: 5},
			check:  func(update gateway.Update) bool { return isCode(update.Error, errcode.DocumentAnalysisTooLarge) },
		},
		"past the timeout": {
			answer: func(ctx context.Context, _ []byte) (ports.ExtractedText, error) {
				<-ctx.Done()
				return ports.ExtractedText{}, ctx.Err()
			},
			limits: gateway.Limits{Documents: gateway.Queue{Timeout: 10 * time.Millisecond}},
			check:  func(update gateway.Update) bool { return isCode(update.Error, errcode.SettingsProviderTimeout) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRig(t, testCase.limits, newExtractor(testCase.answer), nil)
			rig.start(t)
			if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("doc")), "application/pdf"); err != nil {
				t.Fatal(err)
			}
			if update := rig.outcome(t, jobA); !testCase.check(update) {
				t.Errorf("outcome %+v (%v)", update, update.Error)
			}
			if rig.files.count() != 0 {
				t.Error("the upload outlived the run")
			}
		})
	}
}

func TestCancel(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	documents := blocking(release)
	rig := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 4}}, documents, nil)
	rig.start(t)
	for _, id := range []string{jobA, jobB} {
		if _, err := rig.gateway.SubmitDocument(owner, id, rig.upload(t, []byte(id)), "application/pdf"); err != nil {
			t.Fatal(err)
		}
	}
	<-documents.calls // A runs, B waits
	if err := rig.gateway.Cancel(owner, jobB); err != nil {
		t.Fatal(err)
	}
	if update := rig.outcome(t, jobB); !errors.Is(update.Error, context.Canceled) || update.State != gateway.JobCanceled {
		t.Errorf("B %+v", update)
	}
	if err := rig.gateway.Cancel(owner, jobA); err != nil {
		t.Fatal(err)
	}
	if update := rig.outcome(t, jobA); !errors.Is(update.Error, context.Canceled) {
		t.Errorf("A %+v", update)
	}
	if err := rig.gateway.Cancel(owner, jobA); err != nil {
		t.Errorf("a finished job: %v", err)
	}
	if err := rig.gateway.Cancel(gateway.WithIdentity(context.Background(), "other"), jobA); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if rig.files.count() != 0 || rig.uploads.count() != 0 {
		t.Error("a cancelled job's upload is kept")
	}
}

func TestAcknowledgeRefusesAnUnfinishedJob(t *testing.T) {
	rig := newRig(t, gateway.Limits{}, answering(""), nil)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := rig.gateway.Acknowledge(owner, jobA); !errors.Is(err, gateway.ErrInvalidTransition) {
		t.Errorf("a queued job acknowledged: %v", err)
	}
	if !strings.Contains(rig.logs.String(), "transition refused") {
		t.Errorf("the refusal is not logged: %s", rig.logs.String())
	}
}

func TestARestartLosesTheJobsAndSubmitRequeuesThem(t *testing.T) {
	release := make(chan struct{})
	documents := blocking(release)
	rig := newRig(t, gateway.Limits{Documents: gateway.Queue{Workers: 1, Size: 4}}, documents, nil)
	rig.start(t)
	uploadA, uploadB := rig.upload(t, []byte("a")), rig.upload(t, []byte("b"))
	for _, submission := range [][2]string{{jobA, uploadA}, {jobB, uploadB}} {
		if _, err := rig.gateway.SubmitDocument(owner, submission[0], submission[1], "application/pdf"); err != nil {
			t.Fatal(err)
		}
	}
	<-documents.calls
	rig.stop() // A was running, B queued
	if job, _ := rig.jobs.job(jobA); job.State != gateway.JobRunning || rig.files.count() != 2 {
		t.Fatalf("after the stop: %+v, %d files", job, rig.files.count())
	}
	close(release)
	next := newRig(t, gateway.Limits{}, answering("again"), nil)
	next.jobs, next.events, next.uploads, next.files = rig.jobs, rig.events, rig.uploads, rig.files
	next.dependencies.JobStore, next.dependencies.JobEvents, next.dependencies.Uploads, next.dependencies.UploadFiles = rig.jobs, rig.events, rig.uploads, rig.files
	next.gateway = gateway.New(next.dependencies)
	next.start(t)
	for _, id := range []string{jobA, jobB} {
		if update := next.outcome(t, id); !errors.Is(update.Error, gateway.ErrJobLost) || update.State != gateway.JobLost {
			t.Fatalf("%s after the restart: %+v", id, update)
		}
	}
	if job, err := next.gateway.SubmitDocument(owner, jobA, uploadA, "application/pdf"); err != nil || job.State != gateway.JobQueued {
		t.Fatalf("requeue: %+v, %v", job, err)
	}
	if update := next.outcome(t, jobA); update.Result == nil || update.Result.Text != "again" {
		t.Errorf("the requeued job: %+v", update)
	}
	if err := next.gateway.Cancel(owner, jobB); err != nil {
		t.Errorf("cancel a lost job: %v", err)
	}
}

func TestARecoveryThatCannotReadFails(t *testing.T) {
	rig := newRig(t, gateway.Limits{}, answering(""), nil)
	rig.jobs.fail = errors.New("redis down")
	if err := rig.gateway.Run(context.Background()); err == nil {
		t.Error("Run started without its jobs")
	}
}

func TestTheSweeperRemovesOrphans(t *testing.T) {
	rig := newRig(t, gateway.Limits{}, answering(""), nil)
	kept := rig.upload(t, []byte("kept"))
	_ = rig.files.Create("0190a0b0-0000-7000-8000-0000000000ff", 3) // no session
	queued := rig.upload(t, []byte("queued"))
	if _, err := rig.gateway.SubmitDocument(owner, jobA, queued, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	_ = rig.uploads.Delete(context.Background(), queued) // its session expired; its job is unfinished
	rig.start(t)
	var ids []string
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if ids, _ = rig.files.List(); len(ids) < 3 || time.Now().After(deadline) {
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
	rig.ticks <- time.Now() // a second sweep, on the ticker
}

func TestWatch(t *testing.T) {
	release := make(chan struct{})
	documents := blocking(release)
	rig := newRig(t, gateway.Limits{Keepalive: 20 * time.Millisecond}, documents, nil)
	rig.start(t)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("a")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	<-documents.calls
	var updates []gateway.Update
	ctx, cancel := context.WithCancel(owner)
	_ = rig.gateway.Watch(ctx, jobA, "", func(update gateway.Update) error {
		updates = append(updates, update)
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
	_ = rig.gateway.Watch(owner, jobA, updates[0].Cursor, func(update gateway.Update) error { after = append(after, update); return nil })
	if len(after) != 1 || after[0].Result == nil || after[0].Cursor == updates[0].Cursor {
		t.Errorf("after the cursor: %+v", after)
	}
	if err := rig.gateway.Watch(owner, "bad", "", func(gateway.Update) error { return nil }); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("an invalid id: %v", err)
	}
	if err := rig.gateway.Watch(owner, jobB, "", func(gateway.Update) error { return nil }); !errors.Is(err, gateway.ErrJobNotFound) {
		t.Errorf("no job: %v", err)
	}
}

func TestNoDocumentCapabilityWithoutStores(t *testing.T) {
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Documents: answering("")}})
	if _, err := toolkitGateway.BeginUpload(owner, 1, make([]byte, 32)); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("begin: %v", err)
	}
	for name, err := range map[string]error{
		"append": func() error { _, err := toolkitGateway.AppendUpload(owner, "x", 0, nil); return err }(),
		"status": func() error { _, err := toolkitGateway.UploadStatus(owner, "x"); return err }(),
		"submit": func() error { _, err := toolkitGateway.SubmitDocument(owner, jobA, "x", "application/pdf"); return err }(),
		"watch":  toolkitGateway.Watch(owner, jobA, "", nil),
		"cancel": toolkitGateway.Cancel(owner, jobA),
		"ack":    toolkitGateway.Acknowledge(owner, jobA),
	} {
		if !errors.Is(err, gateway.ErrNotConfigured) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := toolkitGateway.Run(ctx); err != nil {
		t.Errorf("Run with no jobs: %v", err)
	}
}

// The logs carry ids, sizes, durations, codes and identity: never the
// document, its text, its media type nor a file name.
func TestTheLogsCarryNoContent(t *testing.T) {
	const secret = "CONFIDENTIAL-quarterly-figures"
	documents := newExtractor(func(context.Context, []byte) (ports.ExtractedText, error) {
		return ports.ExtractedText{Text: secret}, nil
	})
	failing := newExtractor(func(context.Context, []byte) (ports.ExtractedText, error) {
		return ports.ExtractedText{}, errors.New(secret)
	})
	rig := newRig(t, gateway.Limits{}, documents, failing)
	rig.start(t)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte(secret)), "application/pdf; name="+secret); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.gateway.SubmitDocument(owner, jobB, rig.upload(t, []byte(secret)), ports.EPUBMediaType); err != nil {
		t.Fatal(err)
	}
	rig.outcome(t, jobA)
	rig.outcome(t, jobB)
	rig.stop() // the workers log a change just after recording it
	logs := rig.logs.String()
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
	limits := gateway.DefaultLimits()
	if limits.DocumentBytes != 100<<20 || limits.ChunkBytes != 8<<20 || limits.Documents.Workers != 1 || limits.Books.Workers != 2 ||
		limits.Documents.Size != 16 || limits.Documents.Timeout != 300*time.Second || limits.Keepalive != 30*time.Second || limits.Sweep != 5*time.Minute {
		t.Errorf("defaults %+v", limits)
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
	rig := newRig(t, gateway.Limits{}, blocking(release), answering("x"))
	rig.start(t)
	if _, err := rig.gateway.SubmitDocument(owner, jobA, rig.upload(t, []byte("a")), ports.EPUBMediaType); err != nil {
		t.Fatal(err)
	}
	rig.outcome(t, jobA) // succeeded
	_ = rig.gateway.Watch(owner, jobB, "", func(gateway.Update) error { return nil })
	_ = rig.gateway.Watch(owner, "bad", "", func(gateway.Update) error { return nil })
	if _, err := rig.gateway.SubmitDocument(owner, jobC, rig.upload(t, []byte("c")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(owner)
	_ = rig.gateway.Watch(ctx, jobC, "", func(gateway.Update) error { cancel(); return nil }) // running, then given up
	if _, err := rig.gateway.SubmitDocument(owner, jobB, rig.upload(t, []byte("b")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := rig.gateway.Cancel(owner, jobB); err != nil {
		t.Fatal(err)
	}
	rig.outcome(t, jobB) // canceled, never acknowledged
	if watched := gateway.Watched(rig.gateway); watched != 0 {
		t.Errorf("%d jobs still watched", watched)
	}
}

func TestAbortUpload(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	rig := newRig(t, gateway.Limits{}, blocking(release), nil)
	rig.start(t)
	given := rig.upload(t, []byte("given up"))
	if err := rig.gateway.AbortUpload(gateway.WithIdentity(context.Background(), "other"), given); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("another identity: %v", err)
	}
	if err := rig.gateway.AbortUpload(owner, given); err != nil {
		t.Fatal(err)
	}
	if rig.files.count() != 0 || rig.uploads.count() != 0 {
		t.Error("the aborted upload is kept")
	}
	if err := rig.gateway.AbortUpload(owner, given); !errors.Is(err, gateway.ErrUploadNotFound) {
		t.Errorf("a second abort: %v", err)
	}
	used := rig.upload(t, []byte("used"))
	if _, err := rig.gateway.SubmitDocument(owner, jobA, used, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := rig.gateway.AbortUpload(owner, used); err != nil {
		t.Fatal(err)
	}
	if rig.files.count() != 1 {
		t.Error("the upload of a submitted job was aborted")
	}
	if err := gateway.New(gateway.Dependencies{}).AbortUpload(owner, used); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no jobs: %v", err)
	}
}
