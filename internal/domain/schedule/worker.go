package schedule

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// busyDelay is how long a job waits when its conversation is busy.
const busyDelay = time.Minute

// Runner starts a turn on a conversation, as if the user had typed text:
// session.Manager.Start in cmd/assistant. done receives the turn's outcome
// once, then closes.
type Runner interface {
	Start(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error)
}

// startTurn sends the job's text on its conversation, with no attachment,
// no skill and nothing in the context: an ordinary user turn, under the
// same security core. The job succeeds as soon as the turn is accepted;
// the returned channel is the turn's outcome, nil when none was accepted.
func (s *Service) startTurn(ctx context.Context, job ports.Job, now time.Time) <-chan error {
	if s.d.Runner == nil {
		slog.Warn("schedules: job failed", "job", int64(job.ID), "code", "schedule.runner_unavailable")
		s.fail(ctx, job)
		return nil
	}
	done, err := s.d.Runner.Start(ctx, job.Conversation, job.Text)
	if err != nil {
		s.classify(ctx, job, now, err)
		return nil
	}
	if err := s.d.Jobs.Succeed(ctx, job.ID); err != nil {
		slog.Warn("schedules: succeed job", "job", int64(job.ID), "err", err)
	}
	return done
}

// classify ends a job whose turn was refused: a busy conversation puts it
// back in the queue one minute after its claim, without notifying; a
// deleted conversation fails it towards the schedules screen; anything
// else fails it towards its conversation. Only the code is logged.
func (s *Service) classify(ctx context.Context, job ports.Job, now time.Time, err error) {
	code := codeOf(err)
	switch {
	case code == errcode.AgentBusy:
		if err := s.d.Jobs.Release(ctx, job.ID, now.Add(busyDelay)); err != nil {
			slog.Warn("schedules: release job", "job", int64(job.ID), "err", err)
		}
	case errors.Is(err, ports.ErrConversationNotFound):
		slog.Warn("schedules: job failed", "job", int64(job.ID), "code", errcode.ConversationNotFound)
		if err := s.d.Jobs.Fail(ctx, job.ID); err != nil {
			slog.Warn("schedules: fail job", "job", int64(job.ID), "err", err)
		}
		s.notifyTo(ctx, ports.NotifyScheduleFailed, job, ports.NotificationTarget{View: View})
	default:
		slog.Warn("schedules: job failed", "job", int64(job.ID), "code", code)
		s.fail(ctx, job)
	}
}

// watch waits for the end of an accepted turn: schedule.finished when it
// ended normally, nothing when the user stopped it, schedule.failed
// otherwise. It is not waited for at shutdown.
func (s *Service) watch(ctx context.Context, job ports.Job, done <-chan error) {
	err := <-done
	switch {
	case err == nil:
		s.notifyTo(ctx, ports.NotifyScheduleFinished, job, ports.NotificationTarget{Conversation: job.Conversation})
	case errors.Is(err, context.Canceled):
	default:
		slog.Warn("schedules: scheduled turn failed", "job", int64(job.ID), "code", codeOf(err))
		s.notifyFailed(ctx, job)
	}
}

// codeOf is the code of an error, for the logs: never its text.
func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return errcode.Internal
}
