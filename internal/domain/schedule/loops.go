package schedule

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Start fails the jobs a previous process left running, then launches the
// cron loop and the worker. A second Start while running does nothing.
func (s *Service) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, s.cancel = context.WithCancel(ctx)
	// A wake poked before Start is the first pass's business.
	drain(s.wakeCron)
	drain(s.wakeWorker)
	s.failRunning(ctx)
	s.wg.Add(2)
	go s.cronLoop(ctx)
	go s.workerLoop(ctx)
}

// Stop cancels both loops and waits for them and for every job goroutine
// to finish its accept-or-notify step. Safe when never started; the
// service can be started again once it returns.
func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	s.wg.Wait()
	s.mu.Lock()
	s.cancel = nil
	s.mu.Unlock()
}

func drain(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}

// failRunning: a job running at startup may have had its effect already;
// it is failed, never claimed again (at-most-once).
func (s *Service) failRunning(ctx context.Context) {
	jobs, err := s.d.Jobs.FailRunning(ctx)
	if err != nil {
		slog.Warn("schedules: fail running jobs", "err", err)
		return
	}
	for _, j := range jobs {
		s.notifyFailed(ctx, j)
	}
}

func (s *Service) cronLoop(ctx context.Context) {
	defer s.wg.Done()
	first := true
	for {
		wait := s.pass(ctx, first)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-s.wakeCron:
		case <-s.d.Clock.After(wait):
		}
	}
}

// pass looks at every pending schedule once and returns how long to sleep.
// On the first pass, everything already due is missed; afterwards, a due
// time observed more than one minute late is missed, and one observed in
// time is dispatched.
func (s *Service) pass(ctx context.Context, first bool) time.Duration {
	now := s.d.Clock.Now()
	due, err := s.d.Schedules.Due(ctx)
	if err != nil {
		slog.Warn("schedules: list due", "err", err)
		return maxWait
	}
	var soonest time.Time
	missed, dispatched := false, false
	for _, sc := range due {
		upcoming := sc.NextDue
		switch {
		case sc.NextDue.After(now):
		case first || now.Sub(sc.NextDue) > grace:
			missed = s.markMissed(ctx, sc) || missed
			upcoming = time.Time{}
		default:
			var got outcome
			upcoming, got = s.dispatch(ctx, sc)
			dispatched = dispatched || got == dispatchedJob
			missed = missed || got == missedOccurrence
		}
		if upcoming.After(now) && (soonest.IsZero() || upcoming.Before(soonest)) {
			soonest = upcoming
		}
	}
	if missed {
		s.notify(ctx, ports.Notification{
			Source: Source, Code: ports.NotifyScheduleMissed, Target: ports.NotificationTarget{View: View},
		})
	}
	if dispatched {
		poke(s.wakeWorker)
	}
	if !soonest.IsZero() && soonest.Sub(now) < maxWait {
		return soonest.Sub(now)
	}
	return maxWait
}

func (s *Service) markMissed(ctx context.Context, sc ports.Schedule) bool {
	if err := s.d.Schedules.MarkMissed(ctx, sc.ID, sc.NextDue); err != nil {
		if !errors.Is(err, ports.ErrScheduleState) {
			slog.Warn("schedules: mark missed", "schedule", sc.ID, "err", err)
		}
		return false
	}
	s.d.Changed()
	return true
}

// outcome is what a due schedule became in a pass.
type outcome int

const (
	keptUnchanged outcome = iota
	dispatchedJob
	missedOccurrence
)

// dispatch inserts the job of the occurrence sc.NextDue and returns the
// schedule's next due time (zero when none). A cron whose next occurrence
// cannot be computed is missed instead.
func (s *Service) dispatch(ctx context.Context, sc ports.Schedule) (time.Time, outcome) {
	var next time.Time
	if sc.Cron != "" {
		n, err := s.cronNext(sc.Cron, sc.NextDue)
		if err != nil {
			slog.Warn("schedules: next occurrence", "schedule", sc.ID, "err", err)
			if s.markMissed(ctx, sc) {
				return time.Time{}, missedOccurrence
			}
			return time.Time{}, keptUnchanged
		}
		next = n
	}
	err := s.d.Schedules.Dispatch(ctx, sc.ID, sc.NextDue, next)
	switch {
	case err == nil:
		s.d.Changed()
		return next, dispatchedJob
	case errors.Is(err, ports.ErrJobPending), errors.Is(err, ports.ErrScheduleState),
		errors.Is(err, ports.ErrScheduleNotFound):
		// Left unchanged: the next pass decides again, and a late one marks
		// the occurrence missed. A schedule cancelled meanwhile is gone
		// from the next pass.
		return time.Time{}, keptUnchanged
	default:
		slog.Warn("schedules: dispatch", "schedule", sc.ID, "err", err)
		return time.Time{}, keptUnchanged
	}
}

func (s *Service) workerLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		s.claim(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.wakeWorker:
		case <-s.d.Clock.After(maxWait):
		}
	}
}

// claim starts a goroutine per claimed job while a slot is free.
func (s *Service) claim(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case s.slots <- struct{}{}:
		default:
			return // four in flight: a finishing job wakes the worker
		}
		now := s.d.Clock.Now()
		job, ok, err := s.d.Jobs.Claim(ctx, now)
		if err != nil || !ok {
			<-s.slots
			if err != nil && ctx.Err() == nil {
				slog.Warn("schedules: claim", "err", err)
			}
			return
		}
		s.wg.Add(1)
		go s.run(ctx, job, now)
	}
}

// run delivers one job, claimed at now. Its step runs to the end on a
// context that the shutdown does not cancel: Stop waits for it. The
// watcher of an accepted turn starts once the slot is free, untracked.
func (s *Service) run(ctx context.Context, job ports.Job, now time.Time) {
	defer s.wg.Done()
	ctx = context.WithoutCancel(ctx)
	var done <-chan error
	defer func() {
		<-s.slots
		poke(s.wakeWorker)
		if done != nil {
			go s.watch(ctx, job, done)
		}
	}()
	switch job.Kind {
	case ports.ScheduleReminder:
		err := s.d.Notifier.Notify(ctx, ports.Notification{
			Source: Source, Code: ports.NotifyScheduleDue,
			Params: map[string]string{"schedule": string(job.Schedule)},
			Target: ports.NotificationTarget{View: View},
		})
		if err != nil {
			slog.Warn("schedules: reminder not delivered", "job", int64(job.ID), "err", err)
			s.fail(ctx, job)
			return
		}
		if err := s.d.Jobs.Succeed(ctx, job.ID); err != nil {
			slog.Warn("schedules: succeed job", "job", int64(job.ID), "err", err)
		}
	default:
		done = s.startTurn(ctx, job, now)
	}
}

func (s *Service) fail(ctx context.Context, job ports.Job) {
	if err := s.d.Jobs.Fail(ctx, job.ID); err != nil {
		slog.Warn("schedules: fail job", "job", int64(job.ID), "err", err)
	}
	s.notifyFailed(ctx, job)
}

// notifyFailed: schedule.failed names the schedule; the click opens the
// conversation of an agent job, the schedules screen otherwise.
func (s *Service) notifyFailed(ctx context.Context, job ports.Job) {
	target := ports.NotificationTarget{View: View}
	if job.Kind == ports.ScheduleAgentTurn && job.Conversation != "" {
		target = ports.NotificationTarget{Conversation: job.Conversation}
	}
	s.notifyTo(ctx, ports.NotifyScheduleFailed, job, target)
}

// notifyTo sends a notification that names the job's schedule, no text.
func (s *Service) notifyTo(ctx context.Context, code string, job ports.Job, target ports.NotificationTarget) {
	s.notify(ctx, ports.Notification{
		Source: Source, Code: code,
		Params: map[string]string{"schedule": string(job.Schedule)}, Target: target,
	})
}

func (s *Service) notify(ctx context.Context, n ports.Notification) {
	if err := s.d.Notifier.Notify(ctx, n); err != nil {
		slog.Warn("schedules: notify", "code", n.Code, "err", err)
	}
}
