package acceptance_test

import (
	"context"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/modules/schedules"
	"github.com/easycraft/kleia/internal/ports"
)

// The wiring of the schedules tool (E22-3) as cmd/assistant does it: the
// module internal/modules/schedules over schedule.Service, whose
// IsIncognito reads the status recorded when each conversation was
// created. Nothing else in the steps names these.

// scheduleToolName is the name of the tool.
const scheduleToolName = schedules.CreateName

// loggedScheduler is the schedule service as the tool sees it (the
// module's Scheduler), logging each check and write in the order the
// approver and the journal log theirs: a step tells when the schedule was
// checked and written, relative to the dialog.
type loggedScheduler struct {
	svc *schedule.Service
	log *commandtest.Log
}

// Validate is schedule.Service.Validate: read-only, the rules of Create.
func (s *loggedScheduler) Validate(ctx context.Context, d schedule.Draft) error {
	s.log.Add("validate")
	return s.svc.Validate(ctx, d) //nolint:wrapcheck // the service's own error, as the tool receives it
}

// Create is schedule.Service.Create: validates again and writes.
func (s *loggedScheduler) Create(ctx context.Context, d schedule.Draft) (ports.ScheduleID, error) {
	s.log.Add("create")
	return s.svc.Create(ctx, d) //nolint:wrapcheck // the service's own error, as the tool receives it
}

// List is schedule.Service.List, read back by the tool for its result.
func (s *loggedScheduler) List(ctx context.Context) ([]ports.Schedule, error) {
	return s.svc.List(ctx) //nolint:wrapcheck // the service's own error, as the tool receives it
}

// newScheduleTool builds the handler of schedules.create over the
// scheduler, as cmd/assistant does over the service.
func newScheduleTool(s *loggedScheduler) (command.Handler, error) {
	return schedules.New(s), nil
}

// withScheduleIncognito gives the service the incognito status recorded
// when each conversation was created (history.IsIncognito in
// cmd/assistant).
func withScheduleIncognito(d *schedule.Deps, isIncognito func(ports.ConversationID) bool) {
	d.IsIncognito = isIncognito
}
