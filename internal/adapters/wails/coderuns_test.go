package wails_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type codeRunOutcome struct {
	result ports.CodeResult
	err    error
}

type eventCounter struct {
	mu     sync.Mutex
	events []string
}

func (counter *eventCounter) emit(event string) {
	counter.mu.Lock()
	defer counter.mu.Unlock()
	counter.events = append(counter.events, event)
}

func (counter *eventCounter) count() int {
	counter.mu.Lock()
	defer counter.mu.Unlock()
	return len(counter.events)
}

func startCodeRun(ctx context.Context, engine ports.CodeEngine, id, code string) chan codeRunOutcome {
	done := make(chan codeRunOutcome, 1)
	go func() {
		result, err := engine.Run(ctx, ports.CodeRun{
			ID: id, Code: code,
			Limits: ports.CodeLimits{Time: 2 * time.Second, HeapBytes: 1 << 30, TextBytes: 64 << 10},
		})
		done <- codeRunOutcome{result, err}
	}()
	return done
}

func waitForQueue(t *testing.T, service *wails.CodeRunService, ready func(wails.CodeQueueView) bool) wails.CodeQueueView {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if queue := service.Queue(); ready(queue) {
			return queue
		}
	}
	t.Fatalf("the queue never got ready: %+v", service.Queue())
	return wails.CodeQueueView{}
}

func receive(t *testing.T, done chan codeRunOutcome) codeRunOutcome {
	t.Helper()
	select {
	case outcome := <-done:
		return outcome
	case <-time.After(5 * time.Second):
		t.Fatal("the run never returned")
		return codeRunOutcome{}
	}
}

func TestTheEngineTakesARunOnceAndCompletesIt(t *testing.T) {
	events := &eventCounter{}
	service, engine := wails.NewCodeRuns(events.emit)
	done := startCodeRun(context.Background(), engine, "r1", "print(1)")
	queue := waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	run := queue.Runs[0]
	if run.ID != "r1" || run.Code != "print(1)" || run.TimeMs != 2000 || run.HeapBytes != 1<<30 || run.TextBytes != 64<<10 {
		t.Fatalf("run %+v", run)
	}
	if events.count() == 0 {
		t.Fatal("no event told the frontend")
	}
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	if err := service.Start("r1"); err == nil {
		t.Fatal("a run was taken twice")
	}
	if queue := service.Queue(); len(queue.Runs) != 0 {
		t.Fatalf("a taken run is still offered: %+v", queue)
	}
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "ok", Output: "1\n", Value: "None"}); err != nil {
		t.Fatal(err)
	}
	outcome := receive(t, done)
	if outcome.err != nil || outcome.result.Outcome != ports.CodeOK || outcome.result.Output != "1\n" {
		t.Fatalf("outcome %+v", outcome)
	}
	err := service.Complete("r1", wails.CodeResultView{Outcome: "ok"})
	if coded, ok := errcode.As(errors.Unwrap(err)); err == nil || (ok && coded.Code != errcode.CodeRunNotFound) {
		t.Fatalf("a second completion: %v", err)
	}
}

func TestTheFilesOfARunGoThroughTheQueue(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	done := make(chan codeRunOutcome, 1)
	go func() {
		result, err := engine.Run(context.Background(), ports.CodeRun{
			ID: "r1", Code: "summarise()",
			Limits:  ports.CodeLimits{Time: 2 * time.Second, OutputBytes: 50 << 20},
			Inputs:  []ports.CodeFile{{Name: "sales.csv", Data: []byte("month,total")}},
			Outputs: []string{"summary.xlsx"},
		})
		done <- codeRunOutcome{result, err}
	}()
	queue := waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	run := queue.Runs[0]
	if run.OutputBytes != 50<<20 || len(run.Inputs) != 1 || run.Inputs[0].Name != "sales.csv" ||
		string(run.Inputs[0].Data) != "month,total" || len(run.Outputs) != 1 || run.Outputs[0] != "summary.xlsx" {
		t.Fatalf("run %+v", run)
	}
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	result := wails.CodeResultView{
		Outcome: "ok", Files: []wails.CodeFileView{{Name: "summary.xlsx", Data: []byte("PK summary")}}, Unnamed: []string{"debug.png"},
	}
	if err := service.Complete("r1", result); err != nil {
		t.Fatal(err)
	}
	outcome := receive(t, done)
	files := outcome.result.Files
	if outcome.err != nil || len(files) != 1 || files[0].Name != "summary.xlsx" || string(files[0].Data) != "PK summary" ||
		len(outcome.result.Unnamed) != 1 || outcome.result.Unnamed[0] != "debug.png" {
		t.Fatalf("outcome %+v", outcome)
	}
	if err := service.Complete("r1", result); err == nil {
		t.Fatal("a run was completed twice")
	}
}

func TestOutputsOverTheCapAreAnOutcome(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	done := startCodeRun(context.Background(), engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "output_too_large"}); err != nil {
		t.Fatal(err)
	}
	if outcome := receive(t, done); outcome.result.Outcome != ports.CodeOutputTooLarge {
		t.Fatalf("outcome %+v", outcome)
	}
}

func TestARunNotTakenCannotBeCompleted(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startCodeRun(ctx, engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "ok"}); err == nil {
		t.Fatal("a run was completed before the engine took it")
	}
}

func TestAnUnknownOutcomeBecomesAnError(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	done := startCodeRun(context.Background(), engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "exploded"}); err != nil {
		t.Fatal(err)
	}
	outcome := receive(t, done)
	if outcome.result.Outcome != ports.CodeError || outcome.result.Error == "" {
		t.Fatalf("outcome %+v", outcome)
	}
}

func TestAnEngineThatCannotStartSaysSo(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	done := startCodeRun(context.Background(), engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	if err := service.Complete("r1", wails.CodeResultView{Unavailable: true}); err != nil {
		t.Fatal(err)
	}
	if outcome := receive(t, done); !errors.Is(outcome.err, ports.ErrCodeEngineUnavailable) {
		t.Fatalf("outcome %+v", outcome)
	}
}

func TestNoEngineListeningMakesTheRunUnavailable(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil, wails.WithCodeTimeouts(20*time.Millisecond, time.Second))
	outcome := receive(t, startCodeRun(context.Background(), engine, "r1", "x"))
	if !errors.Is(outcome.err, ports.ErrCodeEngineUnavailable) {
		t.Fatalf("outcome %+v", outcome)
	}
	if queue := service.Queue(); len(queue.Runs) != 0 {
		t.Fatalf("the abandoned run is still offered: %+v", queue)
	}
}

func TestATakenRunOutlivesTheStartTimeout(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil, wails.WithCodeTimeouts(20*time.Millisecond, time.Second))
	done := startCodeRun(context.Background(), engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}
	if outcome := receive(t, done); outcome.err != nil {
		t.Fatalf("outcome %+v", outcome)
	}
}

func TestAStoppedRunWaitsForItsInterpreterToBeDestroyed(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil, wails.WithCodeTimeouts(time.Second, 5*time.Second))
	ctx, cancel := context.WithCancel(context.Background())
	done := startCodeRun(ctx, engine, "r1", "while True: pass")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	cancel()
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Stops) == 1 && queue.Stops[0] == "r1" })
	select {
	case outcome := <-done:
		t.Fatalf("the run returned before its interpreter was destroyed: %+v", outcome)
	case <-time.After(30 * time.Millisecond):
	}
	if err := service.Complete("r1", wails.CodeResultView{Outcome: "ok"}); err == nil {
		t.Fatal("a stopped run was completed")
	}
	service.Stopped("r1")
	if outcome := receive(t, done); !errors.Is(outcome.err, context.Canceled) {
		t.Fatalf("outcome %+v", outcome)
	}
	if queue := service.Queue(); len(queue.Stops) != 0 {
		t.Fatalf("queue %+v", queue)
	}
}

func TestAStopThatIsNeverConfirmedEndsAfterTheGrace(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil, wails.WithCodeTimeouts(time.Second, 20*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	done := startCodeRun(ctx, engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	if err := service.Start("r1"); err != nil {
		t.Fatal(err)
	}
	cancel()
	if outcome := receive(t, done); !errors.Is(outcome.err, context.Canceled) {
		t.Fatalf("outcome %+v", outcome)
	}
}

func TestARunCancelledBeforeItWasTakenIsWithdrawn(t *testing.T) {
	service, engine := wails.NewCodeRuns(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := startCodeRun(ctx, engine, "r1", "x")
	waitForQueue(t, service, func(queue wails.CodeQueueView) bool { return len(queue.Runs) == 1 })
	cancel()
	if outcome := receive(t, done); !errors.Is(outcome.err, context.Canceled) {
		t.Fatalf("outcome %+v", outcome)
	}
	if queue := service.Queue(); len(queue.Runs) != 0 || len(queue.Stops) != 0 {
		t.Fatalf("queue %+v", queue)
	}
	if err := service.Start("r1"); err == nil {
		t.Fatal("a withdrawn run was taken")
	}
	service.Stopped("r1")
}
