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
	// NotifyConfigRetired: the configuration held settings this version no
	// longer reads (ADR 0086); they were ignored and removed. Param keys,
	// their names separated by commas.
	NotifyConfigRetired = "config.retired"
)

// NotificationCodes lists the notification codes.
func NotificationCodes() []string {
	return []string{NotifyBudgetExceeded, NotifyValidationPending, NotifyPluginFailed, NotifyConfigRetired}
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
