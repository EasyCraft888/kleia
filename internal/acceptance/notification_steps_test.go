package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

type notifyWorld struct {
	mu        sync.Mutex
	settings  ports.Settings
	center    *wails.NotificationCenter
	approvals *wails.ApprovalService
	native    []string
	opened    []wails.NotificationEntry
	cancel    context.CancelFunc
}

func (w *notifyWorld) Show(id, _, _ string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.native = append(w.native, id)
	return nil
}

func (w *notifyWorld) emit(name string, data any) {
	if e, ok := data.(wails.NotificationEntry); ok && name == wails.NotificationOpenedEvent {
		w.mu.Lock()
		w.opened = append(w.opened, e)
		w.mu.Unlock()
	}
}

func (w *notifyWorld) setup(native bool) {
	w.settings = ports.Settings{
		Notifications: ports.NotificationSettings{Native: native},
		Budget:        &ports.BudgetConfig{MonthlyLimit: 5, Currency: "EUR"},
		Pricing:       []ports.PriceRule{{Provider: "*", Model: "*", InputPerM: 1e6, OutputPerM: 1e6}},
	}
	w.center = wails.NewNotificationCenter(w.emit, w, func() ports.Settings { return w.settings })
	w.approvals = wails.NewApprovalService(wails.Feed(w.center))
}

func (w *notifyWorld) waitList(n int) ([]wails.NotificationEntry, error) {
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if l := noErr(w.center.List()); len(l) == n {
			return l, nil
		}
	}
	return nil, fmt.Errorf("%d notifications expected, got %+v", n, noErr(w.center.List()))
}

func initNotifications(sc *godog.ScenarioContext) {
	var w *notifyWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &notifyWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.cancel != nil {
			w.cancel()
		}
		return ctx, nil
	})
	step(sc, `^native notifications are enabled$`, func() { w.setup(true) })
	step(sc, `^native notifications are disabled$`, func() { w.setup(false) })
	step(sc, `^a validation of "([^"]+)" is requested in the conversation "([^"]+)"$`, func(tool, conv string) error {
		ctx, cancel := context.WithCancel(context.Background())
		w.cancel = cancel
		go func() {
			_, _ = wails.ApprovalPort(w.approvals).Approve(ctx, ports.ApprovalRequest{ID: "a1", Tool: tool, Conversation: ports.ConversationID(conv)})
		}()
		_, err := w.waitList(1)
		return err
	})
	step(sc, `^the centre lists a "([^"]+)" notification for the conversation "([^"]+)"$`, func(code, conv string) error {
		l := noErr(w.center.List())
		if len(l) != 1 || l[0].Code != code || l[0].Conversation != conv {
			return fmt.Errorf("list %+v", l)
		}
		return nil
	})
	step(sc, `^the notification carries no text, only the parameter "([^"]+)" = "([^"]+)"$`, func(key, value string) error {
		l := noErr(w.center.List())
		if len(l[0].Params) != 1 || l[0].Params[key] != value {
			return fmt.Errorf("params %+v", l[0].Params)
		}
		return nil
	})
	step(sc, `^the validation is answered$`, func() error {
		return w.approvals.Respond("a1", wails.ApprovalResponse{Verdict: "rejected"})
	})
	step(sc, `^the centre lists no notification$`, func() error {
		_, err := w.waitList(0)
		return err
	})
	step(sc, `^the interface shows its native notification$`, func() error {
		l := noErr(w.center.List())
		return w.center.ShowNative(l[0].ID, "Validation required", "An action is waiting for your validation.")
	})
	step(sc, `^the user clicks the native notification$`, func() error {
		w.mu.Lock()
		shown := append([]string(nil), w.native...)
		w.mu.Unlock()
		if len(shown) != 1 {
			return errors.New("no native notification shown")
		}
		wails.Feed(w.center).Opened(shown[0])
		return nil
	})
	step(sc, `^the interface is told to open the conversation "([^"]+)"$`, func(conv string) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.opened) != 1 || w.opened[0].Conversation != conv {
			return fmt.Errorf("opened %+v", w.opened)
		}
		return nil
	})
	step(sc, `^no native notification is shown$`, func() error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.native) != 0 {
			return fmt.Errorf("shown %v", w.native)
		}
		return nil
	})
	step(sc, `^the monthly budget of 5 EUR is exceeded$`, func() error {
		store, err := openStore(context.Background(), ":memory:")
		if err != nil {
			return err
		}
		defer func() { _ = store.Close() }()
		tracker, err := cost.NewTracker(store, func() ports.Settings { return w.settings }, cost.WithNotifier(wails.Feed(w.center)))
		if err != nil {
			return err
		}
		return tracker.Record(context.Background(), "c1", "anthropic", "claude", ports.Usage{InputTokens: 4, OutputTokens: 3})
	})
	step(sc, `^the centre lists a "([^"]+)" notification with only amounts$`, func(code string) error {
		l := noErr(w.center.List())
		if len(l) != 1 || l[0].Code != code || l[0].View != "costs" {
			return fmt.Errorf("list %+v", l)
		}
		for key := range l[0].Params {
			if key != "spent" && key != "limit" && key != "currency" {
				return fmt.Errorf("params %+v", l[0].Params)
			}
		}
		return nil
	})
}
