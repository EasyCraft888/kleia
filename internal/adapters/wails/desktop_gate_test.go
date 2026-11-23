package wails

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
)

// switchLock is a ports.Lock whose state the test flips; the gate reads
// Locked only.
type switchLock struct {
	ports.Lock
	locked atomic.Bool
}

func (l *switchLock) Locked() bool { return l.locked.Load() }

// lockedDesktop is a Desktop gated by a lock that starts locked.
func lockedDesktop(t *testing.T) (*Desktop, *switchLock) {
	t.Helper()
	lock := &switchLock{}
	lock.locked.Store(true)
	app := application.New(application.Options{Name: AppName})
	return &Desktop{app: app, window: app.Window.New(), gate: LockGate(lock)}, lock
}

// received listens to name and returns the channel of the data it receives,
// in emit order.
func received(t *testing.T, d *Desktop, name string) <-chan any {
	t.Helper()
	got := make(chan any, 8)
	off := d.app.Event.On(name, func(e *application.CustomEvent) { got <- e.Data })
	t.Cleanup(off)
	return got
}

// next is the next data received, or a failure after a second.
func next(t *testing.T, got <-chan any) any {
	t.Helper()
	select {
	case data := <-got:
		return data
	case <-time.After(time.Second):
		t.Fatal("no event delivered")
		return nil
	}
}

// Events are delivered in emit order: the first one received after the
// unlock being the one emitted after it proves the one emitted while locked
// was dropped (ADR 0042).
func TestEmitDropsEventsWhileLocked(t *testing.T) {
	d, lock := lockedDesktop(t)
	got := received(t, d, "probe")
	d.Emit("probe")
	d.EmitData("probe", "while locked")
	lock.locked.Store(false)
	d.EmitData("probe", "unlocked")
	if data := next(t, got); data != "unlocked" {
		t.Fatalf("first event delivered: %v, want the one emitted after the unlock", data)
	}
	d.Emit("probe")
	if data := next(t, got); data != nil {
		t.Fatalf("event without data delivered %v", data)
	}
}

func TestAgentSinkDropsTheStreamWhileLocked(t *testing.T) {
	d, lock := lockedDesktop(t)
	got := received(t, d, AgentEventName)
	sink := d.AgentSink()
	sink("conv", agent.TextDelta{Text: "while locked"})
	lock.locked.Store(false)
	sink("conv", agent.TextDelta{Text: "unlocked"})
	event, ok := next(t, got).(AgentEvent)
	if !ok || event.Text != "unlocked" {
		t.Fatalf("first event delivered: %+v, want the one emitted after the unlock", event)
	}
}

func TestFileDropsIgnoredWhileLocked(t *testing.T) {
	lock := &switchLock{}
	lock.locked.Store(true)
	var drops []FileDrop
	deliver := gatedDrops(LockGate(lock), func(drop FileDrop) { drops = append(drops, drop) })
	deliver(FileDrop{Paths: []string{"/locked.png"}})
	if len(drops) != 0 {
		t.Fatalf("drop taken while locked: %+v", drops)
	}
	lock.locked.Store(false)
	deliver(FileDrop{Paths: []string{"/unlocked.png"}})
	if len(drops) != 1 || drops[0].Paths[0] != "/unlocked.png" {
		t.Fatalf("drops after the unlock: %+v", drops)
	}
}

func TestFileDropsWithoutGateAreTaken(t *testing.T) {
	var drops []FileDrop
	gatedDrops(nil, func(drop FileDrop) { drops = append(drops, drop) })(FileDrop{Paths: []string{"/a.png"}})
	if len(drops) != 1 {
		t.Fatalf("drops %+v", drops)
	}
}
