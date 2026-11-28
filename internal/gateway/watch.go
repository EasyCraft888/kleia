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
	// Err is a failed, canceled or lost job's failure: the stored error,
	// context.Canceled, or ErrJobLost.
	Err error
}

// Watch sends the caller's job jobID to emit until its outcome: its
// current state first when after is empty, otherwise the changes after the
// cursor after; then its progress at each change, and every
// Limits.Keepalive when nothing changes; then its result or failure,
// which ends the watch. A lost job ends it with ErrJobLost. An error of
// emit, or ctx done, ends it too.
func (g *Gateway) Watch(ctx context.Context, jobID, after string, emit func(Update) error) error {
	j, err := g.jobsFor()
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
	k := jobKey{owner, jobID}
	defer j.watch(k)()
	cursor, send := after, after == ""
	for {
		wake := j.changed(k)
		job, err := j.store.Get(ctx, owner, jobID)
		if err != nil {
			return fmt.Errorf("gateway: watch: %w", err)
		}
		events, err := j.events.Read(ctx, owner, jobID, cursor)
		if err != nil {
			return fmt.Errorf("gateway: watch: %w", err)
		}
		if len(events) > 0 {
			cursor, send = events[len(events)-1].Cursor, true
		}
		if job.State.Terminal() || job.State == JobLost {
			return emit(j.final(job, cursor))
		}
		if send {
			if err := emit(j.progress(job, cursor)); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gateway: watch: %w", ctx.Err())
		case <-wake:
			send = false
		case <-time.After(j.limits.Keepalive):
			send = true
		}
	}
}

func (j *jobs) progress(job Job, cursor string) Update {
	u := Update{Cursor: cursor, State: job.State, Elapsed: elapsed(job, j.now())}
	if q, ok := j.queues[job.Upstream]; ok && job.State == JobQueued {
		u.QueuePosition = q.position(jobKey{job.Owner, job.ID})
	}
	return u
}

// final is a finished or lost job's last update.
func (j *jobs) final(job Job, cursor string) Update {
	u := j.progress(job, cursor)
	switch job.State { //nolint:exhaustive // called on a finished or lost job only
	case JobSucceeded:
		if job.Upstream == upstreamSpeaches {
			u.Transcript = job.Transcript
			if u.Transcript == nil {
				u.Transcript = &ports.Transcript{}
			}
			break
		}
		u.Result = job.Result
		if u.Result == nil {
			u.Result = &ports.ExtractedText{}
		}
	case JobCanceled:
		u.Err = fmt.Errorf("gateway: job canceled: %w", context.Canceled)
	case JobLost:
		u.Err = fmt.Errorf("gateway: job %s: %w", job.ID, ErrJobLost)
	default:
		u.Err = j.rebuild(job.Error)
	}
	return u
}

// Cancel cancels the caller's job jobID: a queued job leaves its queue,
// becomes canceled and its upload is deleted; a running job's context is
// cancelled, and its worker records it canceled; a finished or lost job is
// left as is.
func (g *Gateway) Cancel(ctx context.Context, jobID string) error {
	j, err := g.jobsFor()
	if err != nil {
		return err
	}
	job, err := j.callerJob(ctx, jobID)
	if err != nil {
		return err
	}
	k := jobKey{job.Owner, job.ID}
	if job.State == JobQueued {
		if q, ok := j.queues[job.Upstream]; ok {
			q.remove(k)
		}
		end := j.now()
		if _, err := j.change(ctx, k, JobCanceled, func(r *Job) { r.FinishedAt = end }); err == nil {
			j.dropUpload(ctx, job.UploadID)
			return nil
		}
		// It started meanwhile: cancelled below.
	}
	j.mu.Lock()
	cancel, ok := j.running[k]
	j.mu.Unlock()
	if ok {
		cancel()
		j.log.Info("toolkit job: cancel asked", "job", k.id, "identity", string(k.owner))
	}
	return nil
}

// Ack deletes the caller's finished job jobID, its result and its events.
// An unfinished job is ErrInvalidTransition.
func (g *Gateway) Ack(ctx context.Context, jobID string) error {
	j, err := g.jobsFor()
	if err != nil {
		return err
	}
	job, err := j.callerJob(ctx, jobID)
	if err != nil {
		return err
	}
	if !job.State.Terminal() {
		j.log.Warn("toolkit job: transition refused", "job", job.ID, "identity", string(job.Owner), "from", string(job.State), "to", "deleted")
		return fmt.Errorf("gateway: ack a %s job: %w", job.State, ErrInvalidTransition)
	}
	if err := j.store.Delete(ctx, job.Owner, job.ID); err != nil {
		return fmt.Errorf("gateway: ack: %w", err)
	}
	if err := j.events.Delete(ctx, job.Owner, job.ID); err != nil {
		return fmt.Errorf("gateway: ack: %w", err)
	}
	j.notify(jobKey{job.Owner, job.ID})
	j.log.Info("toolkit job: acknowledged", "job", job.ID, "identity", string(job.Owner), "from", string(job.State), "to", "deleted")
	return nil
}

// callerJob is the caller's job id.
func (j *jobs) callerJob(ctx context.Context, id string) (Job, error) {
	owner, err := ownerOf(ctx)
	if err != nil {
		return Job{}, err
	}
	if id, err = ParseJobID(id); err != nil {
		return Job{}, err
	}
	job, err := j.store.Get(ctx, owner, id)
	if err != nil {
		if errors.Is(err, ErrJobNotFound) {
			return Job{}, fmt.Errorf("gateway: job %s: %w", id, err)
		}
		return Job{}, fmt.Errorf("gateway: read the job: %w", err)
	}
	return job, nil
}
