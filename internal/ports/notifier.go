package ports

import "context"

// Notifier est le port des notifications (natives et centre interne).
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
)

// NotificationCodes lists the notification codes.
func NotificationCodes() []string {
	return []string{NotifyBudgetExceeded, NotifyValidationPending, NotifyPluginFailed}
}

// Notification est une notification : un code et ses paramètres, jamais de
// texte (E7-12). Les paramètres ne contiennent rien de sensible : ils
// peuvent s'afficher sur l'écran verrouillé.
type Notification struct {
	Source string // module, plugin ou cœur à l'origine de la notification
	Code   string
	Params map[string]string
	Target NotificationTarget
}

// NotificationTarget est la destination d'un clic sur la notification.
type NotificationTarget struct {
	Conversation ConversationID
	View         string
}
