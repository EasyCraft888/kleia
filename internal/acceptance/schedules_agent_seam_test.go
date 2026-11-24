package acceptance_test

import (
	"context"
	"log/slog"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// E22-4 seam: the only place the steps of features/schedules/agent_job.feature
// reach what E22-4 created, wired as cmd/assistant does. Nothing else in
// the steps names these.

// scheduleFinished is the code of the notification sent when a scheduled
// turn ends normally.
const scheduleFinished = ports.NotifyScheduleFinished

// withScheduleRunner gives the worker the session manager as the runner of
// its agent jobs, as cmd/assistant does.
func withScheduleRunner(d *schedule.Deps, m *session.Manager) { d.Runner = m }

// onConversationDeleted is the Keeper option of cmd/assistant: once a
// conversation is deleted, its agent schedules are cancelled through the
// schedule service of the moment (svc, nil while Kleia is closed).
func onConversationDeleted(svc func() *schedule.Service) attachment.KeeperOption {
	return attachment.WithOnConversationDeleted(func(ctx context.Context, id ports.ConversationID) {
		s := svc()
		if s == nil {
			return
		}
		if err := s.CancelByConversation(ctx, id); err != nil {
			code := errcode.Internal
			if c, ok := errcode.As(err); ok {
				code = c.Code
			}
			slog.Warn("schedules: cancel the schedules of a deleted conversation", "code", code)
		}
	})
}
