package ports

import (
	"context"
	"errors"
	"time"
)

// ScheduleID identifies a schedule: opaque, stable, carried in the
// parameters of the schedule notifications (never its text).
type ScheduleID string

// JobID identifies a job: the row id of the jobs table.
type JobID int64

// ScheduleKind says what a schedule does when it fires.
type ScheduleKind string

// The schedule kinds.
const (
	// ScheduleReminder sends the notification schedule.due, no model involved.
	ScheduleReminder ScheduleKind = "reminder"
	// ScheduleAgentTurn sends the text as a user message on its conversation.
	ScheduleAgentTurn ScheduleKind = "agent_turn"
)

// SchedulePhase is where a schedule stands. Only the transitions of the
// schedules ADR are allowed; any other is ErrScheduleState.
type SchedulePhase string

// The schedule phases.
const (
	// SchedulePending waits for its next due time.
	SchedulePending SchedulePhase = "pending"
	// ScheduleMissed came due without being observed within the grace.
	ScheduleMissed SchedulePhase = "missed"
	// ScheduleFired is a delivered one-shot reminder, kept until dismissed.
	ScheduleFired SchedulePhase = "fired"
)

// JobState is where a job stands. Succeeded and failed are terminal.
type JobState string

// The job states.
const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
)

// Schedule says when: a next due time and, for a recurring one, a
// five-field cron expression (empty for a one-shot).
type Schedule struct {
	ID           ScheduleID
	Kind         ScheduleKind
	Conversation ConversationID // agent_turn only; empty for a reminder
	Text         string
	Cron         string
	NextDue      time.Time
	Phase        SchedulePhase
	Cancelled    bool
}

// Job says do this once: kind, conversation and text copied from its
// schedule when it was inserted.
type Job struct {
	ID           JobID
	Schedule     ScheduleID
	Kind         ScheduleKind
	Conversation ConversationID
	Text         string
	State        JobState
	NotBefore    time.Time
}

// Errors of the schedule and job stores.
var (
	// ErrScheduleNotFound: no schedule has this id.
	ErrScheduleNotFound = errors.New("schedule not found")
	// ErrScheduleState: the schedule is not in the phase the operation
	// needs (cancelled, already consumed, another occurrence).
	ErrScheduleState = errors.New("schedule in the wrong state")
	// ErrJobPending: the schedule already has a queued or running job.
	ErrJobPending = errors.New("schedule has a pending job")
	// ErrJobState: the job is not running.
	ErrJobState = errors.New("job in the wrong state")
)

// ScheduleStore keeps the schedules. It never reads the clock and never
// parses a cron expression: the caller gives every time.
type ScheduleStore interface {
	// Put stores a new schedule.
	Put(ctx context.Context, s Schedule) error
	// Cancel marks a schedule cancelled and fails its queued job, if any, in
	// one transaction; a running job is left alone. An already cancelled one
	// is nil, an unknown one ErrScheduleNotFound.
	Cancel(ctx context.Context, id ScheduleID) error
	// Due lists the pending schedules not cancelled, by next due time then id.
	Due(ctx context.Context) ([]Schedule, error)
	// MarkMissed moves a pending, not cancelled schedule whose next due time
	// is due to missed; otherwise ErrScheduleState.
	MarkMissed(ctx context.Context, id ScheduleID, due time.Time) error
	// Dispatch consumes the occurrence due of a pending or missed schedule
	// (a missed one when the user runs it) and inserts its job (not before
	// due), in one transaction: a one-shot reminder becomes fired, a one-shot
	// agent_turn is deleted, a cron schedule becomes pending at next.
	// ErrJobPending when the schedule already has a queued or running job
	// (nothing changes), ErrScheduleState when the stored next due time is
	// not due, the schedule is fired or cancelled.
	Dispatch(ctx context.Context, id ScheduleID, due, next time.Time) error
	// List returns the schedules not cancelled, whatever their phase, by
	// next due time then id.
	List(ctx context.Context) ([]Schedule, error)
	// Dismiss puts aside a missed or fired schedule: a missed one-shot and
	// a fired reminder are deleted, a missed cron becomes pending at next.
	// ErrScheduleState when the schedule is pending or cancelled,
	// ErrScheduleNotFound when unknown.
	Dismiss(ctx context.Context, id ScheduleID, next time.Time) error
	// CancelByConversation cancels every agent_turn schedule of a
	// conversation, once it is deleted, and fails their queued jobs, as
	// Cancel does; none is not an error.
	CancelByConversation(ctx context.Context, conv ConversationID) error
}

// JobStore keeps the jobs.
type JobStore interface {
	// Claim moves the oldest queued job whose not-before has passed to
	// running, in one statement; false when there is none.
	Claim(ctx context.Context, now time.Time) (Job, bool, error)
	// Succeed ends a running job; otherwise ErrJobState.
	Succeed(ctx context.Context, id JobID) error
	// Fail ends a running job as failed; otherwise ErrJobState.
	Fail(ctx context.Context, id JobID) error
	// Release puts a running job back to queued, not claimed before
	// notBefore (its conversation was busy); otherwise ErrJobState.
	Release(ctx context.Context, id JobID, notBefore time.Time) error
	// FailRunning fails every running job, at startup, and returns them:
	// a running job is never claimed again.
	FailRunning(ctx context.Context) ([]Job, error)
}
