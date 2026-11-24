package wails

import (
	"context"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SchedulesChangedEvent tells the frontend that a schedule changed, through
// the screen, the loops or a tool: the schedules screen reloads. No payload.
const SchedulesChangedEvent = "schedules:changed"

// ScheduleView is a line of the schedules screen. NextDue is the next due
// time, or the due time of a missed or delivered one, in RFC 3339 in the
// machine's local time with its offset.
type ScheduleView struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Text         string `json:"text"`
	Cron         string `json:"cron,omitempty"`
	NextDue      string `json:"nextDue"`
	Phase        string `json:"phase"`
	Conversation string `json:"conversation,omitempty"`
}

// SchedulesService is the schedules screen (E22-2). It creates reminders
// only (an agent schedule comes from a conversation), and lists, cancels,
// dismisses and runs both kinds, through schedule.Service: a click is a
// direct action of the user.
type SchedulesService struct {
	gated
	svc  *schedule.Service
	zone *time.Location
}

// NewSchedulesService creates the service; zone is the machine's time zone
// (time.Local), in which a typed time is read and every time is sent.
func NewSchedulesService(svc *schedule.Service, zone *time.Location) *SchedulesService {
	return &SchedulesService{svc: svc, zone: zone}
}

// List returns the schedules not cancelled, in no particular order: the
// screen orders them.
func (s *SchedulesService) List() ([]ScheduleView, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	list, err := s.svc.List(context.Background())
	if err != nil {
		return nil, fail(err)
	}
	out := make([]ScheduleView, 0, len(list))
	for _, sc := range list {
		out = append(out, s.view(sc))
	}
	return out, nil
}

func (s *SchedulesService) view(sc ports.Schedule) ScheduleView {
	return ScheduleView{
		ID: string(sc.ID), Kind: string(sc.Kind), Text: sc.Text, Cron: sc.Cron,
		NextDue: sc.NextDue.In(s.zone).Format(time.RFC3339), Phase: string(sc.Phase),
		Conversation: string(sc.Conversation),
	}
}

// CreateReminderAt creates a one-shot reminder at a local wall time
// YYYY-MM-DDTHH:MM[:SS] with no offset, as a datetime-local field sends it.
// A malformed time is schedule.time_invalid, a skipped one
// schedule.time_nonexistent, a past one schedule.time_past.
func (s *SchedulesService) CreateReminderAt(text, at string) (ScheduleView, error) {
	if err := s.closed(); err != nil {
		return ScheduleView{}, err
	}
	when, err := schedule.ParseLocal(at, s.zone)
	if err != nil {
		return ScheduleView{}, fail(schedulesError(err, ""))
	}
	return s.create(schedule.Draft{Kind: ports.ScheduleReminder, Text: text, At: when})
}

// CreateReminderCron creates a reminder repeating on a five-field cron
// expression in local time; any other is schedule.cron_invalid.
func (s *SchedulesService) CreateReminderCron(text, cron string) (ScheduleView, error) {
	if err := s.closed(); err != nil {
		return ScheduleView{}, err
	}
	return s.create(schedule.Draft{Kind: ports.ScheduleReminder, Text: text, Cron: cron})
}

func (s *SchedulesService) create(d schedule.Draft) (ScheduleView, error) {
	ctx := context.Background()
	id, err := s.svc.Create(ctx, d)
	if err != nil {
		return ScheduleView{}, fail(schedulesError(err, ""))
	}
	list, err := s.svc.List(ctx)
	if err != nil {
		return ScheduleView{}, fail(err)
	}
	for _, sc := range list {
		if sc.ID == id {
			return s.view(sc), nil
		}
	}
	return ScheduleView{}, fail(schedulesError(ports.ErrScheduleNotFound, string(id)))
}

// Cancel cancels a schedule: it disappears and never dispatches.
func (s *SchedulesService) Cancel(id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	return fail(schedulesError(s.svc.Cancel(context.Background(), ports.ScheduleID(id)), id))
}

// Dismiss puts aside a missed or delivered schedule.
func (s *SchedulesService) Dismiss(id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	return fail(schedulesError(s.svc.Dismiss(context.Background(), ports.ScheduleID(id)), id))
}

// Run inserts the job of a missed schedule at once; the worker delivers it.
func (s *SchedulesService) Run(id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	return fail(schedulesError(s.svc.Run(context.Background(), ports.ScheduleID(id)), id))
}

// schedulesError gives a refused call its code: an unknown schedule or one
// in another state is schedule.state {id}, a pending job
// schedule.job_pending {id}, a malformed time schedule.time_invalid; the
// codes of the domain pass through.
func schedulesError(err error, id string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ports.ErrScheduleState), errors.Is(err, ports.ErrScheduleNotFound):
		return errcode.Wrap(errcode.ScheduleState, err, "id", id)
	case errors.Is(err, ports.ErrJobPending):
		return errcode.Wrap(errcode.ScheduleJobPending, err, "id", id)
	case errors.Is(err, schedule.ErrTimeFormat):
		return errcode.Wrap(errcode.ScheduleTimeInvalid, err)
	}
	return err
}
