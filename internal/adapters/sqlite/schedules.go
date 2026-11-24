package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// scheduleMigrations is the schema of schedules.db: the schedules and
// their jobs, in one file (epic E22). A published migration is never
// modified.
var scheduleMigrations = []migration{
	{name: "schedules and jobs", sql: `
CREATE TABLE schedules (
	id           TEXT    PRIMARY KEY,
	kind         TEXT    NOT NULL CHECK (kind IN ('reminder', 'agent_turn')),
	conversation TEXT    NOT NULL DEFAULT '',
	text         TEXT    NOT NULL,
	cron         TEXT    NOT NULL DEFAULT '',
	next_due     INTEGER NOT NULL,
	phase        TEXT    NOT NULL DEFAULT 'pending' CHECK (phase IN ('pending', 'missed', 'fired')),
	cancelled    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX schedules_due ON schedules (next_due, id) WHERE phase = 'pending' AND cancelled = 0;
CREATE TABLE jobs (
	id           INTEGER PRIMARY KEY,
	schedule     TEXT    NOT NULL,
	kind         TEXT    NOT NULL CHECK (kind IN ('reminder', 'agent_turn')),
	conversation TEXT    NOT NULL DEFAULT '',
	text         TEXT    NOT NULL,
	state        TEXT    NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'succeeded', 'failed')),
	not_before   INTEGER NOT NULL
);
CREATE UNIQUE INDEX jobs_one_pending ON jobs (schedule) WHERE state IN ('queued', 'running');
CREATE INDEX jobs_queue ON jobs (not_before, id) WHERE state = 'queued';
`},
}

// Schedules is schedules.db: it implements ports.ScheduleStore and
// ports.JobStore. It never reads the clock and never parses cron.
type Schedules struct {
	db *sql.DB
}

var (
	_ ports.ScheduleStore = (*Schedules)(nil)
	_ ports.JobStore      = (*Schedules)(nil)
)

// OpenSchedules opens (or creates) the schedules database.
func OpenSchedules(ctx context.Context, path string) (*Schedules, error) {
	// Dispatch and Dismiss read, then write, while the worker writes on
	// another connection: their transactions take the write lock at once.
	db, err := openWith(ctx, path, scheduleMigrations, url.Values{"_txlock": {"immediate"}})
	if err != nil {
		return nil, err
	}
	return &Schedules{db: db}, nil
}

// Close closes the database.
func (s *Schedules) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("sqlite: close schedules: %w", err)
	}
	return nil
}

// Put implements ports.ScheduleStore.
func (s *Schedules) Put(ctx context.Context, sc ports.Schedule) error {
	if sc.ID == "" {
		return errors.New("sqlite: schedule without an identifier")
	}
	phase := sc.Phase
	if phase == "" {
		phase = ports.SchedulePending
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO schedules
(id, kind, conversation, text, cron, next_due, phase, cancelled) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		string(sc.ID), string(sc.Kind), string(sc.Conversation), sc.Text, sc.Cron, nanos(sc.NextDue),
		string(phase), sc.Cancelled); err != nil {
		return fmt.Errorf("sqlite: put schedule: %w", err)
	}
	return nil
}

// Cancel implements ports.ScheduleStore: the schedule and its queued job,
// in one transaction.
func (s *Schedules) Cancel(ctx context.Context, id ports.ScheduleID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: cancel schedule: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE schedules SET cancelled = 1 WHERE id = ?`, string(id))
	if err != nil {
		return fmt.Errorf("sqlite: cancel schedule: %w", err)
	}
	if err := oneRow(res, ports.ErrScheduleNotFound); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET state = 'failed' WHERE schedule = ? AND state = 'queued'`,
		string(id)); err != nil {
		return fmt.Errorf("sqlite: cancel queued job: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: cancel schedule: %w", err)
	}
	return nil
}

// CancelByConversation implements ports.ScheduleStore: the schedules and
// their queued jobs, in one transaction.
func (s *Schedules) CancelByConversation(ctx context.Context, conv ports.ConversationID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: cancel schedules of a conversation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET state = 'failed' WHERE state = 'queued' AND schedule IN
(SELECT id FROM schedules WHERE kind = 'agent_turn' AND conversation = ?)`, string(conv)); err != nil {
		return fmt.Errorf("sqlite: cancel queued jobs of a conversation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schedules SET cancelled = 1
WHERE kind = 'agent_turn' AND conversation = ? AND cancelled = 0`, string(conv)); err != nil {
		return fmt.Errorf("sqlite: cancel schedules of a conversation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: cancel schedules of a conversation: %w", err)
	}
	return nil
}

// Due implements ports.ScheduleStore.
func (s *Schedules) Due(ctx context.Context) ([]ports.Schedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, conversation, text, cron, next_due, phase, cancelled
FROM schedules WHERE phase = 'pending' AND cancelled = 0 ORDER BY next_due, id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: due schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.Schedule
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: due schedules: %w", err)
	}
	return out, nil
}

// MarkMissed implements ports.ScheduleStore.
func (s *Schedules) MarkMissed(ctx context.Context, id ports.ScheduleID, due time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE schedules SET phase = 'missed'
WHERE id = ? AND phase = 'pending' AND cancelled = 0 AND next_due = ?`, string(id), nanos(due))
	if err != nil {
		return fmt.Errorf("sqlite: mark schedule missed: %w", err)
	}
	return oneRow(res, ports.ErrScheduleState)
}

// Dispatch implements ports.ScheduleStore: the job and the consumed
// occurrence commit together, or neither does.
func (s *Schedules) Dispatch(ctx context.Context, id ports.ScheduleID, due, next time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: dispatch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRowContext(ctx, `SELECT id, kind, conversation, text, cron, next_due, phase, cancelled
FROM schedules WHERE id = ?`, string(id))
	sc, err := scanSchedule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrScheduleNotFound
	}
	if err != nil {
		return err
	}
	if sc.Cancelled || sc.Phase == ports.ScheduleFired || !sc.NextDue.Equal(due) {
		return ports.ErrScheduleState
	}
	if sc.Cron != "" && !next.After(due) {
		return fmt.Errorf("sqlite: dispatch: the next occurrence of %s is not after its due time", id)
	}
	// The partial unique index refuses a second queued or running job of
	// the schedule; DO NOTHING turns that refusal into no row.
	res, err := tx.ExecContext(ctx, `INSERT INTO jobs (schedule, kind, conversation, text, state, not_before)
VALUES (?, ?, ?, ?, 'queued', ?) ON CONFLICT DO NOTHING`,
		string(sc.ID), string(sc.Kind), string(sc.Conversation), sc.Text, nanos(due))
	if err != nil {
		return fmt.Errorf("sqlite: dispatch: insert job: %w", err)
	}
	if err := oneRow(res, ports.ErrJobPending); err != nil {
		return err
	}
	if err := consume(ctx, tx, sc, next); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: dispatch: %w", err)
	}
	return nil
}

// consume applies the schedules ADR to a dispatched occurrence: a cron
// is pending at next (a missed one included), a one-shot reminder is
// fired, a one-shot agent_turn is deleted.
func consume(ctx context.Context, tx *sql.Tx, sc ports.Schedule, next time.Time) error {
	var err error
	switch {
	case sc.Cron != "":
		_, err = tx.ExecContext(ctx, `UPDATE schedules SET next_due = ?, phase = 'pending' WHERE id = ?`,
			nanos(next), string(sc.ID))
	case sc.Kind == ports.ScheduleAgentTurn:
		_, err = tx.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, string(sc.ID))
	default:
		_, err = tx.ExecContext(ctx, `UPDATE schedules SET phase = 'fired' WHERE id = ?`, string(sc.ID))
	}
	if err != nil {
		return fmt.Errorf("sqlite: dispatch: consume: %w", err)
	}
	return nil
}

// List implements ports.ScheduleStore.
func (s *Schedules) List(ctx context.Context) ([]ports.Schedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, conversation, text, cron, next_due, phase, cancelled
FROM schedules WHERE cancelled = 0 ORDER BY next_due, id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.Schedule
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: list schedules: %w", err)
	}
	return out, nil
}

// Dismiss implements ports.ScheduleStore: a missed cron moves to next, any
// other missed or fired schedule is deleted.
func (s *Schedules) Dismiss(ctx context.Context, id ports.ScheduleID, next time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: dismiss: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRowContext(ctx, `SELECT id, kind, conversation, text, cron, next_due, phase, cancelled
FROM schedules WHERE id = ?`, string(id))
	sc, err := scanSchedule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrScheduleNotFound
	}
	if err != nil {
		return err
	}
	if sc.Cancelled || sc.Phase == ports.SchedulePending {
		return ports.ErrScheduleState
	}
	if sc.Cron != "" && sc.Phase == ports.ScheduleMissed {
		if !next.After(sc.NextDue) {
			return fmt.Errorf("sqlite: dismiss: the next occurrence of %s is not after its due time", id)
		}
		_, err = tx.ExecContext(ctx, `UPDATE schedules SET next_due = ?, phase = 'pending' WHERE id = ?`,
			nanos(next), string(id))
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, string(id))
	}
	if err != nil {
		return fmt.Errorf("sqlite: dismiss: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: dismiss: %w", err)
	}
	return nil
}

// Claim implements ports.JobStore, in one UPDATE … RETURNING.
func (s *Schedules) Claim(ctx context.Context, now time.Time) (ports.Job, bool, error) {
	row := s.db.QueryRowContext(ctx, `UPDATE jobs SET state = 'running'
WHERE id = (SELECT id FROM jobs WHERE state = 'queued' AND not_before <= ? ORDER BY not_before, id LIMIT 1)
RETURNING id, schedule, kind, conversation, text, state, not_before`, nanos(now))
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Job{}, false, nil
	}
	if err != nil {
		return ports.Job{}, false, err
	}
	return j, true, nil
}

// Succeed implements ports.JobStore.
func (s *Schedules) Succeed(ctx context.Context, id ports.JobID) error {
	return s.end(ctx, id, ports.JobSucceeded)
}

// Fail implements ports.JobStore.
func (s *Schedules) Fail(ctx context.Context, id ports.JobID) error {
	return s.end(ctx, id, ports.JobFailed)
}

func (s *Schedules) end(ctx context.Context, id ports.JobID, state ports.JobState) error {
	res, err := s.db.ExecContext(ctx, `UPDATE jobs SET state = ? WHERE id = ? AND state = 'running'`,
		string(state), int64(id))
	if err != nil {
		return fmt.Errorf("sqlite: end job: %w", err)
	}
	return oneRow(res, ports.ErrJobState)
}

// Release implements ports.JobStore.
func (s *Schedules) Release(ctx context.Context, id ports.JobID, notBefore time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE jobs SET state = 'queued', not_before = ? WHERE id = ? AND state = 'running'`,
		nanos(notBefore), int64(id))
	if err != nil {
		return fmt.Errorf("sqlite: release job: %w", err)
	}
	return oneRow(res, ports.ErrJobState)
}

// FailRunning implements ports.JobStore.
func (s *Schedules) FailRunning(ctx context.Context) ([]ports.Job, error) {
	rows, err := s.db.QueryContext(ctx, `UPDATE jobs SET state = 'failed' WHERE state = 'running'
RETURNING id, schedule, kind, conversation, text, state, not_before`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: fail running jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: fail running jobs: %w", err)
	}
	return out, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSchedule(r scanner) (ports.Schedule, error) {
	var (
		sc                    ports.Schedule
		id, kind, conv, phase string
		nextDue               int64
	)
	if err := r.Scan(&id, &kind, &conv, &sc.Text, &sc.Cron, &nextDue, &phase, &sc.Cancelled); err != nil {
		return ports.Schedule{}, fmt.Errorf("sqlite: read schedule: %w", err)
	}
	sc.ID, sc.Kind, sc.Conversation = ports.ScheduleID(id), ports.ScheduleKind(kind), ports.ConversationID(conv)
	sc.NextDue, sc.Phase = fromNanos(nextDue), ports.SchedulePhase(phase)
	return sc, nil
}

func scanJob(r scanner) (ports.Job, error) {
	var (
		j                           ports.Job
		id, notBefore               int64
		schedule, kind, conv, state string
	)
	if err := r.Scan(&id, &schedule, &kind, &conv, &j.Text, &state, &notBefore); err != nil {
		return ports.Job{}, fmt.Errorf("sqlite: read job: %w", err)
	}
	j.ID, j.Schedule, j.Kind = ports.JobID(id), ports.ScheduleID(schedule), ports.ScheduleKind(kind)
	j.Conversation, j.State, j.NotBefore = ports.ConversationID(conv), ports.JobState(state), fromNanos(notBefore)
	return j, nil
}

// oneRow returns none when the statement changed no row.
func oneRow(res sql.Result, none error) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	if n == 0 {
		return none
	}
	return nil
}
