package wails_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeNative struct {
	mu    sync.Mutex
	shown []string
}

func (f *fakeNative) Show(id, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shown = append(f.shown, id+"|"+title+"|"+body)
	return nil
}

type recorder struct {
	mu     sync.Mutex
	events []string
	opened []wails.NotificationEntry
}

func (r *recorder) emit(name string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, name)
	if e, ok := data.(wails.NotificationEntry); ok && name == wails.NotificationOpenedEvent {
		r.opened = append(r.opened, e)
	}
}

func TestNotificationCenter(t *testing.T) {
	settings := ports.Settings{Notifications: ports.NotificationSettings{Native: true, Sources: map[string]bool{"email": false}}}
	rec := &recorder{}
	native := &fakeNative{}
	c := wails.NewNotificationCenter(rec.emit, native, func() ports.Settings { return settings })

	_ = wails.Feed(c).Notify(context.Background(), ports.Notification{
		Source: "budget", Code: ports.NotifyBudgetExceeded,
		Params: map[string]string{"spent": "16.00", "limit": "20.00", "currency": "EUR"},
		Target: ports.NotificationTarget{View: "costs"},
	})
	_ = wails.Feed(c).Notify(context.Background(), ports.Notification{Source: "email", Code: "email.received"})
	wails.Feed(c).ValidationRequested(wails.PendingApproval{Conversation: "c1", ApprovalEvent: wails.ApprovalEvent{ID: "a1", Tool: "email.send"}})

	list := noErr(c.List())
	if len(list) != 2 || list[0].Validation != "a1" || list[0].Conversation != "c1" || list[1].View != "costs" {
		t.Fatalf("list %+v (muted source must be ignored)", list)
	}
	if err := c.MarkAllRead(); err != nil {
		t.Fatal(err)
	}
	if l := noErr(c.List()); !l[0].Read || !l[1].Read {
		t.Errorf("not read: %+v", l)
	}
	wails.Feed(c).ValidationResolved("a1")
	if l := noErr(c.List()); len(l) != 1 || l[0].Code != ports.NotifyBudgetExceeded {
		t.Errorf("after resolution: %+v", l)
	}

	if err := c.ShowNative(list[1].ID, "Budget exceeded", "€16.00 of €20.00"); err != nil {
		t.Fatal(err)
	}
	if len(native.shown) != 1 {
		t.Errorf("native %v", native.shown)
	}
	settings.Notifications.Native = false
	if err := c.ShowNative(list[1].ID, "x", "y"); err != nil {
		t.Fatal(err)
	}
	if len(native.shown) != 1 {
		t.Error("native notification shown while disabled")
	}

	wails.Feed(c).Opened(list[1].ID)
	if len(rec.opened) != 1 || rec.opened[0].View != "costs" {
		t.Errorf("opened %+v", rec.opened)
	}
}

// Every notification code has a title in every locale.
func TestNotificationCodesAreTranslated(t *testing.T) {
	for _, locale := range []string{"en", "fr"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "shared", "i18n", "locales", locale+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			t.Fatal(err)
		}
		for _, code := range ports.NotificationCodes() {
			var node any = tree
			for _, part := range strings.Split("notifications.code."+code+".title", ".") {
				m, _ := node.(map[string]any)
				node = m[part]
			}
			if s, _ := node.(string); s == "" {
				t.Errorf("%s: no title for %s", locale, code)
			}
		}
	}
}
