package ports

import "context"

// Notifier is the notification port (native and in-app center).
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}

// Notification codes (E7-8): the interface turns a code and its parameters
// into text in the user's language. Each has a translation
// notifications.<code>.title in the frontend locales.
const (
	// NotifyBudgetExceeded: the month's budget is exceeded; params spent,
	// limit, currency (amounts only).
	NotifyBudgetExceeded = "budget.exceeded"
	// NotifyValidationPending: an action waits for the user's validation;
	// params tool.
	NotifyValidationPending = "validation.pending"
	// NotifyPluginFailed: the plugin lost its instance three times in a row;
	// param id.
	NotifyPluginFailed = "plugin.failed"
	// NotifyScheduleDue: a reminder was delivered; param schedule (its id,
	// never its text).
	NotifyScheduleDue = "schedule.due"
	// NotifyScheduleMissed: one or more schedules came due without being
	// observed in time; no param.
	NotifyScheduleMissed = "schedule.missed"
	// NotifyScheduleFailed: the job of a schedule failed; param schedule.
	NotifyScheduleFailed = "schedule.failed"
	// NotifyScheduleFinished: a scheduled turn ended normally; param
	// schedule, target its conversation.
	NotifyScheduleFinished = "schedule.finished"
)

// NotificationCodes lists the notification codes.
func NotificationCodes() []string {
	return []string{
		NotifyBudgetExceeded, NotifyValidationPending, NotifyPluginFailed,
		NotifyScheduleDue, NotifyScheduleMissed, NotifyScheduleFailed, NotifyScheduleFinished,
	}
}

// Notification is a notification: a code and its parameters, never
// text (E7-12). The parameters hold nothing sensitive: they
// can be shown on the lock screen.
type Notification struct {
	Source string // module, plugin or core that originated the notification
	Code   string
	Params map[string]string
	Target NotificationTarget
}

// NotificationTarget is the destination of a click on the notification.
type NotificationTarget struct {
	Conversation ConversationID
	View         string
}
