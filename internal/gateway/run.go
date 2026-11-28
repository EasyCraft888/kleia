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
func (g *Gateway) Run(ctx context.Context) error {
	j, err := g.jobsFor()
	if err != nil {
		<-ctx.Done()
		return nil
	}
	if err := j.recoverLost(ctx); err != nil {
		return err
	}
	j.sweep(ctx)
	ticks, stop := j.every(j.limits.Sweep)
	defer stop()
	var wg sync.WaitGroup
	for _, q := range j.queues {
		for range q.limits.Workers {
			wg.Go(func() { j.work(ctx, q) })
		}
	}
	for done := false; !done; {
		select {
		case <-ctx.Done():
			done = true
		case <-ticks:
			j.sweep(ctx)
		}
	}
	wg.Wait()
	return nil
}

// recoverLost moves every unfinished job of a previous process to lost.
func (j *jobs) recoverLost(ctx context.Context) error {
	unfinished, err := j.store.Unfinished(ctx)
	if err != nil {
		return fmt.Errorf("gateway: recovery: %w", err)
	}
	for _, job := range unfinished {
		k := jobKey{job.Owner, job.ID}
		if j.ours(k) {
			continue // submitted to this process before the recovery ran
		}
		if _, err := j.change(ctx, k, JobLost, nil); err != nil && !errors.Is(err, ErrInvalidTransition) {
			return fmt.Errorf("gateway: recovery: %w", err)
		}
	}
	return nil
}

// ours tells a job this process queued or runs.
func (j *jobs) ours(k jobKey) bool {
	for _, q := range j.queues {
		if q.position(k) > 0 {
			return true
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	_, running := j.running[k]
	return running
}

// sweep removes the upload files that have neither a session nor an
// unfinished job. A lost job keeps its upload until its session expires.
func (j *jobs) sweep(ctx context.Context) {
	j.upMu.Lock()
	defer j.upMu.Unlock()
	ids, err := j.files.List()
	if err != nil {
		j.log.Warn("toolkit upload: sweep", "error", err.Error())
		return
	}
	unfinished, err := j.store.Unfinished(ctx)
	if err != nil {
		j.log.Warn("toolkit upload: sweep", "error", err.Error())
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
		if _, err := j.uploads.Get(ctx, id); !errors.Is(err, ErrUploadNotFound) {
			continue
		}
		if err := j.files.Remove(id); err != nil {
			j.log.Warn("toolkit upload: sweep", "upload", id, "error", err.Error())
			continue
		}
		j.log.Info("toolkit upload: swept", "upload", id)
	}
}

// work runs q's jobs, one at a time, until ctx is done.
func (j *jobs) work(ctx context.Context, q *queue) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.ready:
		}
		if k, ok := q.pop(); ok {
			j.run(ctx, q, k)
		}
	}
}

// run runs the job k on q's upstream, under its own context: Cancel
// cancels it, Limits' timeout ends it. The upload is deleted as soon as
// the upstream answers, whatever the answer. When ctx ends first (the
// gateway stops), the job is left running: the next process finds it lost,
// its upload kept.
func (j *jobs) run(ctx context.Context, q *queue, k jobKey) {
	jobCtx, cancel := context.WithTimeout(ctx, q.limits.Timeout)
	defer cancel()
	j.mu.Lock()
	j.running[k] = cancel
	j.mu.Unlock()
	defer func() {
		j.mu.Lock()
		delete(j.running, k)
		j.mu.Unlock()
	}()
	start := j.now()
	job, err := j.change(ctx, k, JobRunning, func(r *Job) { r.StartedAt = start })
	if err != nil {
		return // cancelled meanwhile, or the store failed: logged
	}
	res, runErr := j.execute(jobCtx, q, job)
	if ctx.Err() != nil {
		return
	}
	j.dropUpload(ctx, job.UploadID)
	to, failure, result := j.outcome(jobCtx, q, res, runErr)
	end := j.now()
	if _, err := j.change(ctx, k, to, func(r *Job) {
		r.FinishedAt, r.Error, r.Result, r.Transcript = end, failure, result.text, result.transcript
	}); err != nil {
		return
	}
	attrs := []any{"job", k.id, "identity", string(k.owner), "upstream", q.name, "duration_ms", end.Sub(start).Milliseconds()}
	if failure != nil {
		attrs = append(attrs, "code", string(failure.Code), "sentinel", failure.Sentinel)
	}
	j.log.Info("toolkit job: finished", attrs...)
}

// execute reads the job's upload and calls q's upstream.
func (j *jobs) execute(ctx context.Context, q *queue, job Job) (jobResult, error) {
	data, err := j.files.Read(job.UploadID)
	if err != nil {
		return jobResult{}, fmt.Errorf("gateway: read the upload: %w", err)
	}
	res, err := q.run(ctx, job, data)
	if err != nil {
		return res, fmt.Errorf("gateway: %s: %w", q.name, err)
	}
	return res, nil
}

// outcome is the final state of a job that ran: succeeded (a transcript;
// a document with no text included, its empty pages kept), canceled by
// Cancel, failed past its timeout (settings.provider_timeout {id,
// capability}), failed with its error, or failed when a document's text is
// too large to send.
func (j *jobs) outcome(jobCtx context.Context, q *queue, res jobResult, err error) (JobState, *JobError, jobResult) {
	switch {
	// A transcript is not checked against ResultBytes: its size is bounded
	// by the job's max duration (well under a MiB for the default timeout).
	case err == nil && res.transcript != nil:
		return JobSucceeded, nil, res
	case res.text != nil && (err == nil || errors.Is(err, ports.ErrDocumentNoText)):
		text := *res.text
		if size(text) > j.limits.ResultBytes {
			return JobFailed, j.failure(tooLarge(j.limits.ResultBytes)), jobResult{}
		}
		text.Module = ""
		return JobSucceeded, nil, jobResult{text: &text}
	case errors.Is(jobCtx.Err(), context.DeadlineExceeded):
		return JobFailed, j.failure(errcode.New(errcode.SettingsProviderTimeout,
			"id", ports.KleiaToolkit, "capability", string(q.capability))), jobResult{}
	case errors.Is(jobCtx.Err(), context.Canceled):
		return JobCanceled, nil, jobResult{}
	case err == nil:
		err = errJobFailed // an upstream that answered nothing
	}
	return JobFailed, j.failure(err), jobResult{}
}

// size is the bytes of a text, as it is sent.
func size(t ports.ExtractedText) int64 {
	n := int64(len(t.Text))
	for _, p := range t.Pages {
		n += int64(len(p))
	}
	for _, c := range t.Chapters {
		n += int64(len(c.Title) + len(c.Text))
	}
	return n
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
