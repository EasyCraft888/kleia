// Package schedule owns the schedules (epic E22, ADR 0043): the single
// write path of a schedule, the cron loop that turns an observed due time
// into one job, and the worker that claims jobs and delivers them. It
// imports the ports only: the clock and the cron evaluation are injected.
//
// Neither loop runs a tool. The cron loop only inserts jobs (and says once
// that schedules were missed); the worker is the only executor.
package schedule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	// Source is the notification source of every schedule notification.
	Source = "schedules"
	// View is the view a click on a schedule notification opens.
	View = "schedules"
	// grace is how late a due time may be observed and still dispatch.
	grace = time.Minute
	// maxWait bounds every sleep of both loops: monotonic timers do not
	// count the machine's sleep, the wall clock is reread on every wake.
	maxWait = 30 * time.Second
	// slots is the number of jobs run at once.
	slots = 4
)

// Clock is the time of the loops. Both sleep only through After.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Deps are the dependencies of the service.
type Deps struct {
	Schedules ports.ScheduleStore
	Jobs      ports.JobStore
	Notifier  ports.Notifier
	// Next returns the next occurrence of a five-field cron expression
	// strictly after from (robfig/cron ParseStandard in cmd/assistant).
	Next func(expr string, from time.Time) (time.Time, error)
	// Clock is the system clock when nil.
	Clock Clock
	// NewID makes schedule ids: 12 random bytes in hex when nil.
	NewID func() ports.ScheduleID
	// Changed is called once after each committed write of a schedule
	// (create, cancel, dismiss, run, missed, dispatched), outside the
	// transaction: the screen reloads. Nil does nothing.
	Changed func()
	// IsIncognito tells whether a conversation was created incognito
	// (history.IsIncognito in cmd/assistant): an agent_turn is refused on
	// one (D17). Nil: no conversation is incognito.
	IsIncognito func(ports.ConversationID) bool
	// Runner starts the turn of an agent job (session.Manager in
	// cmd/assistant). Nil: every agent job fails, schedule.runner_unavailable.
	Runner Runner
}

// Draft is a schedule to create: a one-shot time (At) or a cron, not both.
type Draft struct {
	Kind         ports.ScheduleKind
	Conversation ports.ConversationID // agent_turn only
	Text         string
	At           time.Time
	Cron         string
}

// Service is the single write path of the schedules and runs both loops.
type Service struct {
	d          Deps
	wakeCron   chan struct{}
	wakeWorker chan struct{}
	slots      chan struct{}

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New builds the service; the loops start with Start.
func New(d Deps) (*Service, error) {
	if d.Schedules == nil || d.Jobs == nil || d.Notifier == nil || d.Next == nil {
		return nil, errors.New("schedule: schedule store, job store, notifier and next are required")
	}
	if d.Clock == nil {
		d.Clock = systemClock{}
	}
	if d.NewID == nil {
		d.NewID = newID
	}
	if d.Changed == nil {
		d.Changed = func() {}
	}
	if d.IsIncognito == nil {
		d.IsIncognito = func(ports.ConversationID) bool { return false }
	}
	return &Service{
		d:          d,
		wakeCron:   make(chan struct{}, 1),
		wakeWorker: make(chan struct{}, 1),
		slots:      make(chan struct{}, slots),
	}, nil
}

func newID() ports.ScheduleID {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return ports.ScheduleID(hex.EncodeToString(b[:]))
}

// Validate checks a draft with the rules of Create and writes nothing: the
// schedules.create tool runs it before asking the user (D18).
func (s *Service) Validate(_ context.Context, d Draft) error {
	_, err := s.validate(d)
	return err
}

// Create validates and stores a schedule, then wakes the cron loop. An
// empty text (or only spaces) is schedule.text_empty, an invalid cron
// schedule.cron_invalid, a time not in the future schedule.time_past
// {now, weekday} (the service's current local time, in RFC 3339, and its
// English weekday), an agent_turn on an incognito conversation
// schedule.incognito; nothing is written then.
func (s *Service) Create(ctx context.Context, d Draft) (ports.ScheduleID, error) {
	sc, err := s.validate(d)
	if err != nil {
		return "", err
	}
	sc.ID = s.d.NewID()
	if err := s.d.Schedules.Put(ctx, sc); err != nil {
		return "", fmt.Errorf("schedule: create: %w", err)
	}
	s.d.Changed()
	poke(s.wakeCron)
	return sc.ID, nil
}

func (s *Service) validate(d Draft) (ports.Schedule, error) {
	switch d.Kind {
	case ports.ScheduleReminder:
		d.Conversation = ""
	case ports.ScheduleAgentTurn:
		if d.Conversation == "" {
			return ports.Schedule{}, errors.New("schedule: an agent_turn needs a conversation")
		}
		if s.d.IsIncognito(d.Conversation) {
			return ports.Schedule{}, fmt.Errorf("schedule: %w", errcode.New(errcode.ScheduleIncognito))
		}
	default:
		return ports.Schedule{}, fmt.Errorf("schedule: unknown kind %q", d.Kind)
	}
	if strings.TrimSpace(d.Text) == "" {
		return ports.Schedule{}, fmt.Errorf("schedule: %w", errcode.New(errcode.ScheduleTextEmpty))
	}
	if !d.At.IsZero() && d.Cron != "" {
		return ports.Schedule{}, errors.New("schedule: a time and a cron are exclusive")
	}
	sc := ports.Schedule{
		Kind: d.Kind, Conversation: d.Conversation, Text: d.Text, Cron: d.Cron,
		NextDue: d.At, Phase: ports.SchedulePending,
	}
	now := s.d.Clock.Now()
	if d.Cron != "" {
		next, err := s.cronNext(d.Cron, now)
		if err != nil {
			return ports.Schedule{}, errcode.Wrap(errcode.ScheduleCronInvalid, err)
		}
		sc.NextDue = next
		return sc, nil
	}
	if !d.At.After(now) {
		local := now.Local()
		return ports.Schedule{}, fmt.Errorf("schedule: %w", errcode.New(errcode.ScheduleTimePast,
			"now", local.Format(time.RFC3339), "weekday", local.Weekday().String()))
	}
	return sc, nil
}

// cronNext accepts exactly five plain fields: no @ descriptor and no
// TZ= or CRON_TZ= prefix, the time zone being the machine's.
func (s *Service) cronNext(expr string, from time.Time) (time.Time, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return time.Time{}, fmt.Errorf("schedule: %d cron fields, want 5", len(fields))
	}
	for _, f := range fields {
		if strings.HasPrefix(f, "@") || strings.Contains(f, "=") {
			return time.Time{}, fmt.Errorf("schedule: cron field %q", f)
		}
	}
	next, err := s.d.Next(expr, from)
	if err != nil {
		return time.Time{}, err
	}
	if !next.After(from) {
		return time.Time{}, errors.New("schedule: cron without a next occurrence")
	}
	return next, nil
}

// Cancel cancels a schedule: it never dispatches again, and its queued
// job, if any, is failed without a notification.
func (s *Service) Cancel(ctx context.Context, id ports.ScheduleID) error {
	if err := s.d.Schedules.Cancel(ctx, id); err != nil {
		return fmt.Errorf("schedule: cancel: %w", err)
	}
	s.d.Changed()
	poke(s.wakeCron)
	return nil
}

// CancelByConversation cancels every agent schedule of a deleted
// conversation (D19); a conversation with none is not an error.
func (s *Service) CancelByConversation(ctx context.Context, id ports.ConversationID) error {
	if err := s.d.Schedules.CancelByConversation(ctx, id); err != nil {
		return fmt.Errorf("schedule: cancel by conversation: %w", err)
	}
	s.d.Changed()
	poke(s.wakeCron)
	return nil
}

// List returns the schedules not cancelled: pending, missed and fired.
func (s *Service) List(ctx context.Context) ([]ports.Schedule, error) {
	list, err := s.d.Schedules.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("schedule: list: %w", err)
	}
	return list, nil
}

// Dismiss puts aside a missed or fired schedule: a missed cron goes back
// to pending at its next future occurrence, any other one is deleted.
// A pending, cancelled or unknown one is ports.ErrScheduleState or
// ports.ErrScheduleNotFound.
func (s *Service) Dismiss(ctx context.Context, id ports.ScheduleID) error {
	sc, err := s.find(ctx, id)
	if err != nil {
		return fmt.Errorf("schedule: dismiss: %w", err)
	}
	var next time.Time
	if sc.Cron != "" && sc.Phase == ports.ScheduleMissed {
		if next, err = s.cronNext(sc.Cron, s.d.Clock.Now()); err != nil {
			return fmt.Errorf("schedule: dismiss: %w", err)
		}
	}
	if err := s.d.Schedules.Dismiss(ctx, id, next); err != nil {
		return fmt.Errorf("schedule: dismiss: %w", err)
	}
	s.d.Changed()
	poke(s.wakeCron)
	return nil
}

// Run inserts the job of a missed schedule at once, with no grace: a
// one-shot reminder becomes fired, a one-shot agent_turn is deleted, a
// cron goes back to pending at its next future occurrence. Anything but a
// missed schedule is ports.ErrScheduleState; a schedule whose previous
// job is still queued or running is ports.ErrJobPending.
func (s *Service) Run(ctx context.Context, id ports.ScheduleID) error {
	sc, err := s.find(ctx, id)
	if err != nil {
		return fmt.Errorf("schedule: run: %w", err)
	}
	if sc.Phase != ports.ScheduleMissed {
		return fmt.Errorf("schedule: run: %w", ports.ErrScheduleState)
	}
	var next time.Time
	if sc.Cron != "" {
		if next, err = s.cronNext(sc.Cron, s.d.Clock.Now()); err != nil {
			return fmt.Errorf("schedule: run: %w", err)
		}
	}
	if err := s.d.Schedules.Dispatch(ctx, id, sc.NextDue, next); err != nil {
		return fmt.Errorf("schedule: run: %w", err)
	}
	s.d.Changed()
	poke(s.wakeWorker)
	poke(s.wakeCron)
	return nil
}

// find reads a schedule not cancelled; any other is ErrScheduleNotFound.
func (s *Service) find(ctx context.Context, id ports.ScheduleID) (ports.Schedule, error) {
	list, err := s.d.Schedules.List(ctx)
	if err != nil {
		return ports.Schedule{}, fmt.Errorf("list: %w", err)
	}
	for _, sc := range list {
		if sc.ID == id {
			return sc, nil
		}
	}
	return ports.Schedule{}, ports.ErrScheduleNotFound
}

// poke wakes a loop without blocking; one pending wake is enough.
func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
