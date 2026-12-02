//go:build !server

package wails

import (
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// NativeNotifications enables the system notifications: a click shows the
// window and opens the notification's target (opened receives its id).
func (desktop *Desktop) NativeNotifications(opened func(id string)) NativeNotifier {
	service := notifications.New()
	desktop.app.RegisterService(bindable(service))
	service.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			return
		}
		desktop.window.Show().Focus()
		opened(result.Response.ID)
	})
	return nativeNotifier{service: service}
}

type nativeNotifier struct {
	service *notifications.NotificationService
}

func (notifier nativeNotifier) Show(id, title, body string) error {
	if ok, err := notifier.service.CheckNotificationAuthorization(); err == nil && !ok {
		if ok, err := notifier.service.RequestNotificationAuthorization(); err != nil || !ok {
			return fmt.Errorf("notifications: not authorized: %w", err)
		}
	}
	if err := notifier.service.SendNotification(notifications.NotificationOptions{ID: id, Title: title, Body: body}); err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	return nil
}
