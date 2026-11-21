//go:build server

package wails

// NativeNotifications returns no notifier in server mode: a browser tab has
// no system notifications, and the Wails service needs an app bundle to start.
// The in-app notification centre keeps working.
func (d *Desktop) NativeNotifications(func(id string)) NativeNotifier {
	return nil
}
