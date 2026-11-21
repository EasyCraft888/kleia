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
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *NotificationCenter) add(e NotificationEntry) {
	e.ID, e.At = newID(), c.now().Format(time.RFC3339)
	c.mu.Lock()
	c.entries = append(c.entries, e)
	c.mu.Unlock()
	c.emit(NotificationAddedEvent, e)
	c.emit(NotificationsChangedEvent, nil)
}

// Notify implements ports.Notifier. A source muted in the settings is
// ignored.
func (c *NotificationCenter) Notify(_ context.Context, n ports.Notification) error {
	if c.settings != nil {
		if on, set := c.settings().Notifications.Sources[n.Source]; set && !on {
			return nil
		}
	}
	c.add(NotificationEntry{
		Source: n.Source, Code: n.Code, Params: n.Params,
		Conversation: string(n.Target.Conversation), View: n.Target.View,
	})
	return nil
}

// ValidationRequested adds the notification of a pending validation.
func (c *NotificationCenter) ValidationRequested(p PendingApproval) {
	c.add(NotificationEntry{
		Source: "validation", Code: ports.NotifyValidationPending, Params: map[string]string{"tool": p.Tool},
		Conversation: p.Conversation, Validation: p.ID,
	})
}

// ValidationResolved removes the notification of an answered validation.
func (c *NotificationCenter) ValidationResolved(id string) {
	c.mu.Lock()
	kept := c.entries[:0]
	for _, e := range c.entries {
		if e.Validation != id {
			kept = append(kept, e)
		}
	}
	c.entries = kept
	c.mu.Unlock()
	c.emit(NotificationsChangedEvent, nil)
}

// List returns the notifications, most recent first.
func (c *NotificationCenter) List() []NotificationEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]NotificationEntry, 0, len(c.entries))
	for i := len(c.entries) - 1; i >= 0; i-- {
		out = append(out, c.entries[i])
	}
	return out
}

func (c *NotificationCenter) mark(match func(NotificationEntry) bool) {
	c.mu.Lock()
	for i := range c.entries {
		if match(c.entries[i]) {
			c.entries[i].Read = true
		}
	}
	c.mu.Unlock()
	c.emit(NotificationsChangedEvent, nil)
}

// MarkRead marks a notification as read.
func (c *NotificationCenter) MarkRead(id string) {
	c.mark(func(e NotificationEntry) bool { return e.ID == id })
}

// MarkAllRead marks every notification as read.
func (c *NotificationCenter) MarkAllRead() {
	c.mark(func(NotificationEntry) bool { return true })
}

// ShowNative shows a system notification for an entry, with the title and
// body written by the frontend in the user's language. Nothing is shown
// when native notifications are off in the settings.
func (c *NotificationCenter) ShowNative(id, title, body string) {
	if c.native == nil || (c.settings != nil && !c.settings().Notifications.Native) {
		return
	}
	if err := c.native.Show(id, title, body); err != nil {
		slog.Warn("native notification", "err", err)
	}
}

// Opened is called when the user clicks a native notification.
func (c *NotificationCenter) Opened(id string) {
	c.mu.Lock()
	var found *NotificationEntry
	for i := range c.entries {
		if c.entries[i].ID == id {
			c.entries[i].Read = true
			e := c.entries[i]
			found = &e
		}
	}
	c.mu.Unlock()
	if found != nil {
		c.emit(NotificationOpenedEvent, *found)
		c.emit(NotificationsChangedEvent, nil)
	}
}
