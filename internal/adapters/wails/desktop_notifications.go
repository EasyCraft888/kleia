//go:build !server

package wails

import (
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// NativeNotifications enables the system notifications: a click shows the
// window and opens the notification's target (opened receives its id).
func (d *Desktop) NativeNotifications(opened func(id string)) NativeNotifier {
	service := notifications.New()
	d.app.RegisterService(application.NewService(service))
	service.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			return
		}
		d.window.Show().Focus()
		opened(result.Response.ID)
	})
	return nativeNotifier{service: service}
}

type nativeNotifier struct {
	service *notifications.NotificationService
}

func (n nativeNotifier) Show(id, title, body string) error {
	if ok, err := n.service.CheckNotificationAuthorization(); err == nil && !ok {
		if ok, err := n.service.RequestNotificationAuthorization(); err != nil || !ok {
			return fmt.Errorf("notifications: not authorized: %w", err)
		}
	}
	if err := n.service.SendNotification(notifications.NotificationOptions{ID: id, Title: title, Body: body}); err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	return nil
}
