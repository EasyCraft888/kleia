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
	gated
	mu       sync.Mutex
	entries  []NotificationEntry
	emit     func(event string, data any)
	native   NativeNotifier
	settings func() ports.Settings
	now      func() time.Time
}

var (
	_ ports.Notifier   = (*NotificationFeed)(nil)
	_ ApprovalObserver = (*NotificationFeed)(nil)
)

// NotificationFeed is the Go side of the centre: what the application
// notifies, the validations it follows, and the clicks on native
// notifications. It is not bound: every exported method of a bound service
// is callable from the window and gated while locked, while these keep
// recording in the background (ADR 0042).
type NotificationFeed struct{ c *NotificationCenter }

// Feed returns the Go side of the centre.
func Feed(c *NotificationCenter) *NotificationFeed { return &NotificationFeed{c} }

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
func (f *NotificationFeed) Notify(_ context.Context, n ports.Notification) error {
	c := f.c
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
func (f *NotificationFeed) ValidationRequested(p PendingApproval) {
	f.c.add(NotificationEntry{
		Source: "validation", Code: ports.NotifyValidationPending, Params: map[string]string{"tool": p.Tool},
		Conversation: p.Conversation, Validation: p.ID,
	})
}

// ValidationResolved removes the notification of an answered validation.
func (f *NotificationFeed) ValidationResolved(id string) {
	c := f.c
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
func (c *NotificationCenter) List() ([]NotificationEntry, error) {
	if err := c.closed(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]NotificationEntry, 0, len(c.entries))
	for i := len(c.entries) - 1; i >= 0; i-- {
		out = append(out, c.entries[i])
	}
	return out, nil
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
func (c *NotificationCenter) MarkRead(id string) error {
	if err := c.closed(); err != nil {
		return err
	}
	c.mark(func(e NotificationEntry) bool { return e.ID == id })
	return nil
}

// MarkAllRead marks every notification as read.
func (c *NotificationCenter) MarkAllRead() error {
	if err := c.closed(); err != nil {
		return err
	}
	c.mark(func(NotificationEntry) bool { return true })
	return nil
}

// ShowNative shows a system notification for an entry, with the title and
// body written by the frontend in the user's language. Nothing is shown
// when native notifications are off in the settings.
func (c *NotificationCenter) ShowNative(id, title, body string) error {
	if err := c.closed(); err != nil {
		return err
	}
	if c.native == nil || (c.settings != nil && !c.settings().Notifications.Native) {
		return nil
	}
	if err := c.native.Show(id, title, body); err != nil {
		slog.Warn("native notification", "err", err)
	}
	return nil
}

// Opened is called when the user clicks a native notification.
func (f *NotificationFeed) Opened(id string) {
	c := f.c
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
