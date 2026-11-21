package ports

import "context"

// Notifier est le port des notifications (natives et centre interne).
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}

// Notification est une notification. Title et Body ne contiennent jamais de
// contenu sensible : ils peuvent s'afficher sur l'écran verrouillé.
type Notification struct {
	Source string // module, plugin ou cœur à l'origine de la notification
	Title  string
	Body   string
	Target NotificationTarget
}

// NotificationTarget est la destination d'un clic sur la notification.
type NotificationTarget struct {
	Conversation ConversationID
	View         string
}
