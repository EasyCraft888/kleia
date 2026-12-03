package wails

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// CodeRunsChangedEvent tells the frontend that a run is waiting for the
// engine, or that a run must be stopped.
const CodeRunsChangedEvent = "coderuns:changed"

// Defaults of the code run service.
const (
	// CodeStartTimeout is how long a run waits for the frontend to take it:
	// past it, no engine is listening.
	CodeStartTimeout = 30 * time.Second
	// CodeStopGrace is how long a stopped run waits for the frontend to say
	// its interpreter was destroyed.
	CodeStopGrace = 3 * time.Second
)

// CodeRunView is a run as the engine receives it.
type CodeRunView struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	// TimeMs, HeapBytes and TextBytes are the caps of the run.
	TimeMs    int64 `json:"timeMs"`
	HeapBytes int64 `json:"heapBytes"`
	TextBytes int   `json:"textBytes"`
	// OutputBytes caps the files read back from /out, all together.
	OutputBytes int64 `json:"outputBytes"`
	// Inputs are copied under /in before the code runs; Outputs are the
	// names under /out read back after it.
	Inputs  []CodeFileView `json:"inputs"`
	Outputs []string       `json:"outputs"`
}

// CodeFileView is a file of a run: a file name and its bytes (base64 in
// JSON).
type CodeFileView struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

// CodeQueueView is what the engine has to do: runs to start, runs to stop.
type CodeQueueView struct {
	Runs  []CodeRunView `json:"runs"`
	Stops []string      `json:"stops"`
}

// CodeResultView is a run's result, from the engine.
type CodeResultView struct {
	Outcome string `json:"outcome"`
	Output  string `json:"output"`
	Value   string `json:"value"`
	Error   string `json:"error"`
	// Files are the named outputs the code wrote; Unnamed, the names of
	// the files it left in /out without the run naming them.
	Files   []CodeFileView `json:"files"`
	Unnamed []string       `json:"unnamed"`
	// Unavailable: the engine could not start an interpreter.
	Unavailable bool `json:"unavailable"`
}

func codeFileViews(files []ports.CodeFile) []CodeFileView {
	views := make([]CodeFileView, 0, len(files))
	for _, file := range files {
		views = append(views, CodeFileView{Name: file.Name, Data: file.Data})
	}
	return views
}

func codeFiles(views []CodeFileView) []ports.CodeFile {
	files := make([]ports.CodeFile, 0, len(views))
	for _, view := range views {
		files = append(files, ports.CodeFile{Name: view.Name, Data: view.Data})
	}
	return files
}

type codeRun struct {
	view     CodeRunView
	queued   time.Time
	started  bool
	stopping bool
	result   chan CodeResultView
	stopped  chan struct{}
}

// codeQueue holds the runs between the core and the frontend's engine.
type codeQueue struct {
	mu           sync.Mutex
	runs         map[string]*codeRun
	emit         func(event string)
	startTimeout time.Duration
	stopGrace    time.Duration
}

// CodeRunService is the frontend's side of the code runs (ADR 0087): the
// engine takes a queued run, runs it in an interpreter of the isolated
// frame and completes it. Its methods are bound to the main document, never
// to the frame. Running a run is not one of them: only the core runs code,
// through the ports.CodeEngine NewCodeRuns returns.
type CodeRunService struct {
	queue *codeQueue
}

// codeEngine implements ports.CodeEngine over the queue. It is not bound.
type codeEngine struct {
	queue *codeQueue
}

var _ ports.CodeEngine = codeEngine{}

// CodeRunOption changes a default of NewCodeRuns.
type CodeRunOption func(queue *codeQueue)

// WithCodeTimeouts replaces the start timeout and the stop grace (tests).
func WithCodeTimeouts(start, stopGrace time.Duration) CodeRunOption {
	return func(queue *codeQueue) { queue.startTimeout, queue.stopGrace = start, stopGrace }
}

// NewCodeRuns creates the bound service and the engine the core runs code
// with; emit sends a Wails event.
func NewCodeRuns(emit func(event string), options ...CodeRunOption) (*CodeRunService, ports.CodeEngine) {
	if emit == nil {
		emit = func(string) {}
	}
	queue := &codeQueue{runs: map[string]*codeRun{}, emit: emit, startTimeout: CodeStartTimeout, stopGrace: CodeStopGrace}
	for _, option := range options {
		option(queue)
	}
	return &CodeRunService{queue: queue}, codeEngine{queue: queue}
}

// Run implements ports.CodeEngine.
func (engine codeEngine) Run(ctx context.Context, request ports.CodeRun) (ports.CodeResult, error) {
	service := engine.queue
	run := &codeRun{
		view: CodeRunView{
			ID: request.ID, Code: request.Code, TimeMs: request.Limits.Time.Milliseconds(),
			HeapBytes: request.Limits.HeapBytes, TextBytes: request.Limits.TextBytes, OutputBytes: request.Limits.OutputBytes,
			Inputs: codeFileViews(request.Inputs), Outputs: append([]string{}, request.Outputs...),
		},
		queued:  time.Now(),
		result:  make(chan CodeResultView, 1),
		stopped: make(chan struct{}),
	}
	service.mu.Lock()
	service.runs[request.ID] = run
	service.mu.Unlock()
	defer service.forget(request.ID)
	service.emit(CodeRunsChangedEvent)

	unclaimed := time.NewTimer(service.startTimeout)
	defer unclaimed.Stop()
	for {
		select {
		case result := <-run.result:
			if result.Unavailable {
				return ports.CodeResult{}, ports.ErrCodeEngineUnavailable
			}
			return ports.CodeResult{
				Outcome: ports.CodeOutcome(result.Outcome), Output: result.Output, Value: result.Value, Error: result.Error,
				Files: codeFiles(result.Files), Unnamed: result.Unnamed,
			}, nil
		case <-unclaimed.C:
			service.mu.Lock()
			started := run.started
			service.mu.Unlock()
			if !started {
				return ports.CodeResult{}, fmt.Errorf("no engine took the run within %s: %w", service.startTimeout, ports.ErrCodeEngineUnavailable)
			}
		case <-ctx.Done():
			service.stop(run)
			return ports.CodeResult{}, fmt.Errorf("code run: %w", context.Cause(ctx))
		}
	}
}

// stop asks the frontend to destroy the run's interpreter, and waits a
// little for it to say so (audit K-24): a run is never left running behind
// an answer.
func (service *codeQueue) stop(run *codeRun) {
	service.mu.Lock()
	started := run.started
	run.stopping = started
	service.mu.Unlock()
	if !started {
		return
	}
	service.emit(CodeRunsChangedEvent)
	select {
	case <-run.stopped:
	case <-time.After(service.stopGrace):
		slog.Warn("code run: the engine did not confirm the stop", "run", run.view.ID, "grace", service.stopGrace)
	}
}

func (service *codeQueue) forget(id string) {
	service.mu.Lock()
	delete(service.runs, id)
	service.mu.Unlock()
}

// Queue returns the runs waiting for the engine, oldest first, and the runs
// it must stop.
func (bound *CodeRunService) Queue() CodeQueueView {
	service := bound.queue
	service.mu.Lock()
	defer service.mu.Unlock()
	queue := CodeQueueView{Runs: []CodeRunView{}, Stops: []string{}}
	waiting := make([]*codeRun, 0, len(service.runs))
	for id, run := range service.runs {
		switch {
		case run.stopping:
			queue.Stops = append(queue.Stops, id)
		case !run.started:
			waiting = append(waiting, run)
		}
	}
	sort.Slice(waiting, func(first, second int) bool { return waiting[first].queued.Before(waiting[second].queued) })
	for _, run := range waiting {
		queue.Runs = append(queue.Runs, run.view)
	}
	sort.Strings(queue.Stops)
	return queue
}

// Start takes a waiting run for the engine; a run is taken once.
func (bound *CodeRunService) Start(id string) error {
	service := bound.queue
	service.mu.Lock()
	defer service.mu.Unlock()
	run, ok := service.runs[id]
	if !ok || run.started {
		return fail(errcode.New(errcode.CodeRunNotFound, "id", id))
	}
	run.started = true
	return nil
}

// Complete hands a started run's result back, once.
func (bound *CodeRunService) Complete(id string, result CodeResultView) error {
	service := bound.queue
	service.mu.Lock()
	run, ok := service.runs[id]
	if ok && (!run.started || run.stopping) {
		ok = false
	}
	if ok {
		delete(service.runs, id)
	}
	service.mu.Unlock()
	if !ok {
		return fail(errcode.New(errcode.CodeRunNotFound, "id", id))
	}
	switch ports.CodeOutcome(result.Outcome) {
	case ports.CodeOK, ports.CodeError, ports.CodeTimeout, ports.CodeMemory, ports.CodeOutputLimit, ports.CodeOutputTooLarge:
	default:
		if !result.Unavailable {
			result = CodeResultView{Outcome: string(ports.CodeError), Error: "the engine returned an unknown outcome: " + result.Outcome}
		}
	}
	run.result <- result
	return nil
}

// Stopped says the engine destroyed the interpreter of a stopped run.
func (bound *CodeRunService) Stopped(id string) {
	service := bound.queue
	service.mu.Lock()
	run, ok := service.runs[id]
	if ok && run.stopping {
		run.stopping = false
		close(run.stopped)
	}
	service.mu.Unlock()
}
