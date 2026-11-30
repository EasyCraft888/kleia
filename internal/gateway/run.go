package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Run runs the jobs until ctx is done. First the recovery: every job left
// queued or running by the previous process becomes lost, its event
// published, before any worker starts. Then the sweeper, at once and every
// Limits.Sweep, and each upstream's workers. A gateway without the document
// capability waits for ctx. A failed recovery is returned: the gateway
// does not serve jobs it cannot tell apart.
func (gateway *Gateway) Run(ctx context.Context) error {
	engine, err := gateway.jobsFor()
	if err != nil {
		<-ctx.Done()
		return nil
	}
	if err := engine.recoverLost(ctx); err != nil {
		return err
	}
	engine.sweep(ctx)
	ticks, stop := engine.every(engine.limits.Sweep)
	defer stop()
	var wg sync.WaitGroup
	for _, queue := range engine.queues {
		for range queue.limits.Workers {
			wg.Go(func() { engine.work(ctx, queue) })
		}
	}
	for done := false; !done; {
		select {
		case <-ctx.Done():
			done = true
		case <-ticks:
			engine.sweep(ctx)
		}
	}
	wg.Wait()
	return nil
}

// recoverLost moves every unfinished job of a previous process to lost.
func (engine *jobEngine) recoverLost(ctx context.Context) error {
	unfinished, err := engine.store.Unfinished(ctx)
	if err != nil {
		return fmt.Errorf("gateway: recovery: %w", err)
	}
	for _, job := range unfinished {
		key := jobKey{job.Owner, job.ID}
		if engine.ours(key) {
			continue // submitted to this process before the recovery ran
		}
		if _, err := engine.change(ctx, key, JobLost, nil); err != nil && !errors.Is(err, ErrInvalidTransition) {
			return fmt.Errorf("gateway: recovery: %w", err)
		}
	}
	return nil
}

// ours tells a job this process queued or runs.
func (engine *jobEngine) ours(key jobKey) bool {
	for _, queue := range engine.queues {
		if queue.position(key) > 0 {
			return true
		}
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	_, running := engine.running[key]
	return running
}

// sweep removes the upload files that have neither a session nor an
// unfinished job. A lost job keeps its upload until its session expires.
func (engine *jobEngine) sweep(ctx context.Context) {
	engine.uploadMu.Lock()
	defer engine.uploadMu.Unlock()
	ids, err := engine.files.List()
	if err != nil {
		engine.log.Warn("toolkit upload: sweep", "error", err.Error())
		return
	}
	unfinished, err := engine.store.Unfinished(ctx)
	if err != nil {
		engine.log.Warn("toolkit upload: sweep", "error", err.Error())
		return
	}
	used := map[string]bool{}
	for _, job := range unfinished {
		used[job.UploadID] = true
	}
	for _, id := range ids {
		if used[id] {
			continue
		}
		if _, err := engine.uploads.Get(ctx, id); !errors.Is(err, ErrUploadNotFound) {
			continue
		}
		if err := engine.files.Remove(id); err != nil {
			engine.log.Warn("toolkit upload: sweep", "upload", id, "error", err.Error())
			continue
		}
		engine.log.Info("toolkit upload: swept", "upload", id)
	}
}

// work runs queue's jobs, one at a time, until ctx is done.
func (engine *jobEngine) work(ctx context.Context, queue *queue) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-queue.ready:
		}
		if key, ok := queue.pop(); ok {
			engine.run(ctx, queue, key)
		}
	}
}

// run runs the job key on queue's upstream, under its own context: Cancel
// cancels it, Limits' timeout ends it. The upload is deleted as soon as
// the upstream answers, whatever the answer. When ctx ends first (the
// gateway stops), the job is left running: the next process finds it lost,
// its upload kept.
func (engine *jobEngine) run(ctx context.Context, queue *queue, key jobKey) {
	jobCtx, cancel := context.WithTimeout(ctx, queue.limits.Timeout)
	defer cancel()
	engine.mu.Lock()
	engine.running[key] = cancel
	engine.mu.Unlock()
	defer func() {
		engine.mu.Lock()
		delete(engine.running, key)
		engine.mu.Unlock()
	}()
	start := engine.now()
	job, err := engine.change(ctx, key, JobRunning, func(updated *Job) { updated.StartedAt = start })
	if err != nil {
		return // cancelled meanwhile, or the store failed: logged
	}
	answer, runErr := engine.execute(jobCtx, queue, job)
	if ctx.Err() != nil {
		return
	}
	engine.dropUpload(ctx, job.UploadID)
	to, failure, result := engine.outcome(jobCtx, queue, answer, runErr)
	end := engine.now()
	if _, err := engine.change(ctx, key, to, func(updated *Job) {
		updated.FinishedAt, updated.Error, updated.Result, updated.Transcript = end, failure, result.text, result.transcript
	}); err != nil {
		return
	}
	attributes := []any{"job", key.id, "identity", string(key.owner), "upstream", queue.name, "duration_ms", end.Sub(start).Milliseconds()}
	if failure != nil {
		attributes = append(attributes, "code", string(failure.Code), "sentinel", failure.Sentinel)
	}
	engine.log.Info("toolkit job: finished", attributes...)
}

// execute reads the job's upload and calls queue's upstream.
func (engine *jobEngine) execute(ctx context.Context, queue *queue, job Job) (jobResult, error) {
	data, err := engine.files.Read(job.UploadID)
	if err != nil {
		return jobResult{}, fmt.Errorf("gateway: read the upload: %w", err)
	}
	answer, err := queue.run(ctx, job, data)
	if err != nil {
		return answer, fmt.Errorf("gateway: %s: %w", queue.name, err)
	}
	return answer, nil
}

// outcome is the final state of a job that ran: succeeded (a transcript;
// a document with no text included, its empty pages kept), canceled by
// Cancel, failed past its timeout (settings.provider_timeout {id,
// capability}), failed with its error, or failed when a document's text is
// too large to send.
func (engine *jobEngine) outcome(jobCtx context.Context, queue *queue, answer jobResult, err error) (JobState, *JobError, jobResult) {
	switch {
	// A transcript is not checked against ResultBytes: its size is bounded
	// by the job's max duration (well under a MiB for the default timeout).
	case err == nil && answer.transcript != nil:
		return JobSucceeded, nil, answer
	case answer.text != nil && (err == nil || errors.Is(err, ports.ErrDocumentNoText)):
		text := *answer.text
		if size(text) > engine.limits.ResultBytes {
			return JobFailed, engine.failure(tooLarge(engine.limits.ResultBytes)), jobResult{}
		}
		text.Module = ""
		return JobSucceeded, nil, jobResult{text: &text}
	case errors.Is(jobCtx.Err(), context.DeadlineExceeded):
		return JobFailed, engine.failure(errcode.New(errcode.SettingsProviderTimeout,
			"id", ports.KleiaToolkit, "capability", string(queue.capability))), jobResult{}
	case errors.Is(jobCtx.Err(), context.Canceled):
		return JobCanceled, nil, jobResult{}
	case err == nil:
		err = errJobFailed // an upstream that answered nothing
	}
	return JobFailed, engine.failure(err), jobResult{}
}

// size is the bytes of a text, as it is sent.
func size(text ports.ExtractedText) int64 {
	total := int64(len(text.Text))
	for _, page := range text.Pages {
		total += int64(len(page))
	}
	for _, chapter := range text.Chapters {
		total += int64(len(chapter.Title) + len(chapter.Text))
	}
	return total
}

// elapsed is how long the job has been running, or ran.
func elapsed(job Job, now time.Time) time.Duration {
	switch {
	case job.StartedAt.IsZero():
		return 0
	case job.State == JobRunning:
		return now.Sub(job.StartedAt)
	case !job.FinishedAt.IsZero():
		return job.FinishedAt.Sub(job.StartedAt)
	}
	return 0
}
