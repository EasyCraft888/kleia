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

func (fake *fakeNative) Show(id, title, body string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.shown = append(fake.shown, id+"|"+title+"|"+body)
	return nil
}

type recorder struct {
	mu     sync.Mutex
	events []string
	opened []wails.NotificationEntry
}

func (recorder *recorder) emit(name string, data any) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	recorder.events = append(recorder.events, name)
	if entry, ok := data.(wails.NotificationEntry); ok && name == wails.NotificationOpenedEvent {
		recorder.opened = append(recorder.opened, entry)
	}
}

func TestNotificationCenter(t *testing.T) {
	settings := ports.Settings{Notifications: ports.NotificationSettings{Native: true, Sources: map[string]bool{"email": false}}}
	recorded := &recorder{}
	native := &fakeNative{}
	center := wails.NewNotificationCenter(recorded.emit, native, func() ports.Settings { return settings })

	_ = center.Notify(context.Background(), ports.Notification{
		Source: "budget", Code: ports.NotifyBudgetExceeded,
		Params: map[string]string{"spent": "16.00", "limit": "20.00", "currency": "EUR"},
		Target: ports.NotificationTarget{View: "costs"},
	})
	_ = center.Notify(context.Background(), ports.Notification{Source: "email", Code: "email.received"})
	center.ValidationRequested(wails.PendingApproval{Conversation: "c1", ApprovalEvent: wails.ApprovalEvent{ID: "a1", Tool: "email.send"}})

	list := center.List()
	if len(list) != 2 || list[0].Validation != "a1" || list[0].Conversation != "c1" || list[1].View != "costs" {
		t.Fatalf("list %+v (muted source must be ignored)", list)
	}
	center.MarkAllRead()
	if entries := center.List(); !entries[0].Read || !entries[1].Read {
		t.Errorf("not read: %+v", entries)
	}
	center.ValidationResolved("a1")
	if entries := center.List(); len(entries) != 1 || entries[0].Code != ports.NotifyBudgetExceeded {
		t.Errorf("after resolution: %+v", entries)
	}

	center.ShowNative(list[1].ID, "Budget exceeded", "€16.00 of €20.00")
	if len(native.shown) != 1 {
		t.Errorf("native %v", native.shown)
	}
	settings.Notifications.Native = false
	center.ShowNative(list[1].ID, "x", "y")
	if len(native.shown) != 1 {
		t.Error("native notification shown while disabled")
	}

	center.Opened(list[1].ID)
	if len(recorded.opened) != 1 || recorded.opened[0].View != "costs" {
		t.Errorf("opened %+v", recorded.opened)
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
				object, _ := node.(map[string]any)
				node = object[part]
			}
			if text, _ := node.(string); text == "" {
				t.Errorf("%s: no title for %s", locale, code)
			}
		}
	}
}
