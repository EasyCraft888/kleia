package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Update is one message of Watch: the job's progress, or its outcome
// (Result or Err), which is the last.
type Update struct {
	// Cursor resumes the watch after this update. Opaque.
	Cursor string
	State  JobState
	// QueuePosition is the job's place in its queue, 1 first; 0 when it is
	// not queued.
	QueuePosition int
	Elapsed       time.Duration
	// Result is a succeeded document job's text.
	Result *ports.ExtractedText
	// Transcript is a succeeded transcription job's transcript.
	Transcript *ports.Transcript
	// Error is a failed, canceled or lost job's failure: the stored error,
	// context.Canceled, or ErrJobLost.
	Error error
}

// Watch sends the caller's job jobID to emit until its outcome: its
// current state first when after is empty, otherwise the changes after the
// cursor after; then its progress at each change, and every
// Limits.Keepalive when nothing changes; then its result or failure,
// which ends the watch. A lost job ends it with ErrJobLost. An error of
// emit, or ctx done, ends it too.
func (gateway *Gateway) Watch(ctx context.Context, jobID, after string, emit func(Update) error) error {
	engine, err := gateway.jobsFor()
	if err != nil {
		return err
	}
	owner, err := ownerOf(ctx)
	if err != nil {
		return err
	}
	if jobID, err = ParseJobID(jobID); err != nil {
		return err
	}
	key := jobKey{owner, jobID}
	defer engine.watch(key)()
	cursor, send := after, after == ""
	for {
		wake := engine.changed(key)
		job, err := engine.store.Get(ctx, owner, jobID)
		if err != nil {
			return fmt.Errorf("gateway: watch: %w", err)
		}
		events, err := engine.events.Read(ctx, owner, jobID, cursor)
		if err != nil {
			return fmt.Errorf("gateway: watch: %w", err)
		}
		if len(events) > 0 {
			cursor, send = events[len(events)-1].Cursor, true
		}
		if job.State.Terminal() || job.State == JobLost {
			return emit(engine.final(job, cursor))
		}
		if send {
			if err := emit(engine.progress(job, cursor)); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gateway: watch: %w", ctx.Err())
		case <-wake:
			send = false
		case <-time.After(engine.limits.Keepalive):
			send = true
		}
	}
}

func (engine *jobEngine) progress(job Job, cursor string) Update {
	update := Update{Cursor: cursor, State: job.State, Elapsed: elapsed(job, engine.now())}
	if queue, ok := engine.queues[job.Upstream]; ok && job.State == JobQueued {
		update.QueuePosition = queue.position(jobKey{job.Owner, job.ID})
	}
	return update
}

// final is a finished or lost job's last update.
func (engine *jobEngine) final(job Job, cursor string) Update {
	update := engine.progress(job, cursor)
	switch job.State { //nolint:exhaustive // called on a finished or lost job only
	case JobSucceeded:
		if job.Upstream == upstreamSpeaches {
			update.Transcript = job.Transcript
			if update.Transcript == nil {
				update.Transcript = &ports.Transcript{}
			}
			break
		}
		update.Result = job.Result
		if update.Result == nil {
			update.Result = &ports.ExtractedText{}
		}
	case JobCanceled:
		update.Error = fmt.Errorf("gateway: job canceled: %w", context.Canceled)
	case JobLost:
		update.Error = fmt.Errorf("gateway: job %s: %w", job.ID, ErrJobLost)
	default:
		update.Error = engine.rebuild(job.Error)
	}
	return update
}

// Cancel cancels the caller's job jobID: a queued job leaves its queue,
// becomes canceled and its upload is deleted; a running job's context is
// cancelled, and its worker records it canceled; a finished or lost job is
// left as is.
func (gateway *Gateway) Cancel(ctx context.Context, jobID string) error {
	engine, err := gateway.jobsFor()
	if err != nil {
		return err
	}
	job, err := engine.callerJob(ctx, jobID)
	if err != nil {
		return err
	}
	key := jobKey{job.Owner, job.ID}
	if job.State == JobQueued {
		if queue, ok := engine.queues[job.Upstream]; ok {
			queue.remove(key)
		}
		end := engine.now()
		if _, err := engine.change(ctx, key, JobCanceled, func(updated *Job) { updated.FinishedAt = end }); err == nil {
			engine.dropUpload(ctx, job.UploadID)
			return nil
		}
		// It started meanwhile: cancelled below.
	}
	engine.mu.Lock()
	cancel, ok := engine.running[key]
	engine.mu.Unlock()
	if ok {
		cancel()
		engine.log.Info("toolkit job: cancel asked", "job", key.id, "identity", string(key.owner))
	}
	return nil
}

// Acknowledge deletes the caller's finished job jobID, its result and its events.
// An unfinished job is ErrInvalidTransition.
func (gateway *Gateway) Acknowledge(ctx context.Context, jobID string) error {
	engine, err := gateway.jobsFor()
	if err != nil {
		return err
	}
	job, err := engine.callerJob(ctx, jobID)
	if err != nil {
		return err
	}
	if !job.State.Terminal() {
		engine.log.Warn("toolkit job: transition refused", "job", job.ID, "identity", string(job.Owner), "from", string(job.State), "to", "deleted")
		return fmt.Errorf("gateway: ack a %s job: %w", job.State, ErrInvalidTransition)
	}
	if err := engine.store.Delete(ctx, job.Owner, job.ID); err != nil {
		return fmt.Errorf("gateway: ack: %w", err)
	}
	if err := engine.events.Delete(ctx, job.Owner, job.ID); err != nil {
		return fmt.Errorf("gateway: ack: %w", err)
	}
	engine.notify(jobKey{job.Owner, job.ID})
	engine.log.Info("toolkit job: acknowledged", "job", job.ID, "identity", string(job.Owner), "from", string(job.State), "to", "deleted")
	return nil
}

// callerJob is the caller's job id.
func (engine *jobEngine) callerJob(ctx context.Context, id string) (Job, error) {
	owner, err := ownerOf(ctx)
	if err != nil {
		return Job{}, err
	}
	if id, err = ParseJobID(id); err != nil {
		return Job{}, err
	}
	job, err := engine.store.Get(ctx, owner, id)
	if err != nil {
		if errors.Is(err, ErrJobNotFound) {
			return Job{}, fmt.Errorf("gateway: job %s: %w", id, err)
		}
		return Job{}, fmt.Errorf("gateway: read the job: %w", err)
	}
	return job, nil
}
