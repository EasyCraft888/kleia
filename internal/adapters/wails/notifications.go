package wails

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Events of the notification centre.
const (
	// NotificationsChangedEvent: the list changed (new, read, resolved).
	NotificationsChangedEvent = "notifications:changed"
	// NotificationAddedEvent carries a new NotificationEntry: the frontend
	// shows a toast, or asks for a native notification in the background.
	NotificationAddedEvent = "notifications:added"
	// NotificationOpenedEvent carries the NotificationEntry clicked in a
	// native notification: the frontend opens its target.
	NotificationOpenedEvent = "notifications:opened"
)

// NotificationEntry is a notification of the internal centre: a code and its
// parameters, never text.
type NotificationEntry struct {
	ID     string            `json:"id"`
	Source string            `json:"source"`
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
	// Conversation and View are the target of a click.
	Conversation string `json:"conversation,omitempty"`
	View         string `json:"view,omitempty"`
	// At is an RFC 3339 date.
	At   string `json:"at"`
	Read bool   `json:"read"`
	// Validation: the notification of a pending validation, removed once
	// answered.
	Validation string `json:"validation,omitempty"`
}

// NativeNotifier shows a system notification (Wails notifications service).
type NativeNotifier interface {
	Show(id, title, body string) error
}

// NotificationCenter implements ports.Notifier for the interface: the
// internal centre, and the native notifications the frontend writes in the
// user's language.
type NotificationCenter struct {
	mu       sync.Mutex
	entries  []NotificationEntry
	emit     func(event string, data any)
	native   NativeNotifier
	settings func() ports.Settings
	now      func() time.Time
}

var _ ports.Notifier = (*NotificationCenter)(nil)

// NewNotificationCenter creates the centre. emit sends a Wails event (nil:
// none); native may be nil.
func NewNotificationCenter(emit func(event string, data any), native NativeNotifier, settings func() ports.Settings) *NotificationCenter {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &NotificationCenter{emit: emit, native: native, settings: settings, now: time.Now}
}

func newID() string {
	var random [8]byte
	_, _ = rand.Read(random[:])
	return hex.EncodeToString(random[:])
}

func (center *NotificationCenter) add(entry NotificationEntry) {
	entry.ID, entry.At = newID(), center.now().Format(time.RFC3339)
	center.mu.Lock()
	center.entries = append(center.entries, entry)
	center.mu.Unlock()
	center.emit(NotificationAddedEvent, entry)
	center.emit(NotificationsChangedEvent, nil)
}

// Notify implements ports.Notifier. A source muted in the settings is
// ignored.
func (center *NotificationCenter) Notify(_ context.Context, notification ports.Notification) error {
	if center.settings != nil {
		if on, set := center.settings().Notifications.Sources[notification.Source]; set && !on {
			return nil
		}
	}
	center.add(NotificationEntry{
		Source: notification.Source, Code: notification.Code, Params: notification.Params,
		Conversation: string(notification.Target.Conversation), View: notification.Target.View,
	})
	return nil
}

// ValidationRequested adds the notification of a pending validation.
func (center *NotificationCenter) ValidationRequested(pending PendingApproval) {
	center.add(NotificationEntry{
		Source: "validation", Code: ports.NotifyValidationPending, Params: map[string]string{"tool": pending.Tool},
		Conversation: pending.Conversation, Validation: pending.ID,
	})
}

// ValidationResolved removes the notification of an answered validation.
func (center *NotificationCenter) ValidationResolved(id string) {
	center.mu.Lock()
	kept := center.entries[:0]
	for _, entry := range center.entries {
		if entry.Validation != id {
			kept = append(kept, entry)
		}
	}
	center.entries = kept
	center.mu.Unlock()
	center.emit(NotificationsChangedEvent, nil)
}

// List returns the notifications, most recent first.
func (center *NotificationCenter) List() []NotificationEntry {
	center.mu.Lock()
	defer center.mu.Unlock()
	out := make([]NotificationEntry, 0, len(center.entries))
	for i := len(center.entries) - 1; i >= 0; i-- {
		out = append(out, center.entries[i])
	}
	return out
}

func (center *NotificationCenter) mark(match func(NotificationEntry) bool) {
	center.mu.Lock()
	for i := range center.entries {
		if match(center.entries[i]) {
			center.entries[i].Read = true
		}
	}
	center.mu.Unlock()
	center.emit(NotificationsChangedEvent, nil)
}

// MarkRead marks a notification as read.
func (center *NotificationCenter) MarkRead(id string) {
	center.mark(func(entry NotificationEntry) bool { return entry.ID == id })
}

// MarkAllRead marks every notification as read.
func (center *NotificationCenter) MarkAllRead() {
	center.mark(func(NotificationEntry) bool { return true })
}

// ShowNative shows a system notification for an entry, with the title and
// body written by the frontend in the user's language. Nothing is shown
// when native notifications are off in the settings.
func (center *NotificationCenter) ShowNative(id, title, body string) {
	if center.native == nil || (center.settings != nil && !center.settings().Notifications.Native) {
		return
	}
	if err := center.native.Show(id, title, body); err != nil {
		slog.Warn("native notification", "err", err)
	}
}

// Opened is called when the user clicks a native notification.
func (center *NotificationCenter) Opened(id string) {
	center.mu.Lock()
	var found *NotificationEntry
	for i := range center.entries {
		if center.entries[i].ID == id {
			center.entries[i].Read = true
			entry := center.entries[i]
			found = &entry
		}
	}
	center.mu.Unlock()
	if found != nil {
		center.emit(NotificationOpenedEvent, *found)
		center.emit(NotificationsChangedEvent, nil)
	}
}
