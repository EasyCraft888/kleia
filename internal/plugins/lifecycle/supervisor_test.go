package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

type noteLog struct {
	mu    sync.Mutex
	items []ports.Notification
	err   error
	on    func()
}

func (n *noteLog) Notify(_ context.Context, note ports.Notification) error {
	n.mu.Lock()
	n.items = append(n.items, note)
	err := n.err
	on := n.on
	n.mu.Unlock()
	if on != nil {
		on()
	}
	return err
}

func (n *noteLog) list() []ports.Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]ports.Notification, len(n.items))
	copy(out, n.items)
	return out
}

type fakeInst struct {
	lost   chan struct{}
	ctx    context.Context
	closed atomic.Bool
}

func (f *fakeInst) Close(context.Context) error {
	f.closed.Store(true)
	return nil
}

func (f *fakeInst) Lost() <-chan struct{} { return f.lost }

type fixture struct {
	t     *testing.T
	sup   *Supervisor
	reg   *registry.Registry
	core  *command.Core
	notes *noteLog
}

func newFixture(t *testing.T, run Runner, wait WaitFunc) *fixture {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	reg := registry.New()
	notes := &noteLog{}
	if wait == nil {
		wait = func(context.Context, int) error { return nil }
	}
	sup, err := New(Deps{Registry: reg, Notifier: notes, Run: run, Wait: wait})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Shutdown(context.Background()) })
	return &fixture{t: t, sup: sup, reg: reg, core: env.Core, notes: notes}
}

func (f *fixture) opt(id string) host.Options {
	return host.Options{ID: id, WASM: []byte{0}, Registry: f.reg, Core: f.core}
}

func (f *fixture) register(name string) {
	f.t.Helper()
	h := commandtest.NewHandler(name)
	cmd, err := f.core.Wrap(h)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.reg.Register(cmd); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) has(name string) bool {
	return slices.Contains(f.reg.Names(), name)
}

func TestThreeStartFailuresNotifyOnce(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	var attempts []int
	fix := newFixture(t, func(context.Context, host.Options) (Instance, error) {
		calls.Add(1)
		return nil, errors.New("start failed")
	}, func(_ context.Context, attempt int) error {
		mu.Lock()
		attempts = append(attempts, attempt)
		mu.Unlock()
		return nil
	})
	fix.register("local.weather.forecast")
	fix.register("local.other.keep")
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if fix.has("local.weather.forecast") {
		t.Fatal("weather tool still registered")
	}
	if !fix.has("local.other.keep") {
		t.Fatal("other plugin tool was removed")
	}
	if fix.sup.Phase("weather") != PhaseFailed || calls.Load() != 3 {
		t.Fatalf("phase %s starts %d", fix.sup.Phase("weather"), calls.Load())
	}
	mu.Lock()
	got := append([]int(nil), attempts...)
	mu.Unlock()
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("waits %v", got)
	}
	notes := fix.notes.list()
	if len(notes) != 1 || notes[0].Code != ports.NotifyPluginFailed || notes[0].Source != "plugin" {
		t.Fatalf("notes %+v", notes)
	}
	if len(notes[0].Params) != 1 || notes[0].Params["id"] != "weather" {
		t.Fatalf("params %v", notes[0].Params)
	}
	fix.sup.Loss("weather")
	if len(fix.notes.list()) != 1 || calls.Load() != 3 {
		t.Fatal("fourth loss notified or restarted")
	}
}

func TestGuestErrorDoesNotCount(t *testing.T) {
	var mu sync.Mutex
	var inst *fakeInst
	fix := newFixture(t, func(ctx context.Context, opt host.Options) (Instance, error) {
		h := commandtest.NewHandler("local.weather.forecast")
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{}, errors.New("guest failed")
		}
		cmd, err := opt.Core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := opt.Registry.Register(cmd); err != nil {
			return nil, err
		}
		created := &fakeInst{lost: make(chan struct{}), ctx: ctx}
		mu.Lock()
		inst = created
		mu.Unlock()
		return created, nil
	}, nil)
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	res, err := fix.reg.Execute(context.Background(), command.Invocation{}, ports.ToolCall{
		Name: "local.weather.forecast",
		Args: json.RawMessage(`{}`),
	})
	if err != nil || res.Status != command.StatusFailed {
		t.Fatalf("call %s %v", res.Status, err)
	}
	mu.Lock()
	closed := inst.closed.Load()
	mu.Unlock()
	if closed || fix.sup.Failures("weather") != 0 || fix.sup.Phase("weather") != PhaseServing || !fix.has("local.weather.forecast") {
		t.Fatalf("phase %s failures %d closed %v names %v", fix.sup.Phase("weather"), fix.sup.Failures("weather"), closed, fix.reg.Names())
	}
	if len(fix.notes.list()) != 0 {
		t.Fatal("guest error notified")
	}
}

func TestOffThenOnStartsFromZero(t *testing.T) {
	var calls atomic.Int32
	fix := newFixture(t, func(ctx context.Context, opt host.Options) (Instance, error) {
		if calls.Add(1) <= 3 {
			return nil, errors.New("start failed")
		}
		h := commandtest.NewHandler("local.weather.forecast")
		cmd, err := opt.Core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := opt.Registry.Register(cmd); err != nil {
			return nil, err
		}
		return &fakeInst{lost: make(chan struct{}), ctx: ctx}, nil
	}, nil)
	fix.register("local.weather.forecast")
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	before := len(fix.notes.list())
	if err := fix.sup.Off(context.Background(), "weather"); err != nil {
		t.Fatal(err)
	}
	if fix.sup.Phase("weather") != PhaseStopped || fix.sup.Failures("weather") != 0 || fix.has("local.weather.forecast") {
		t.Fatalf("after off phase %s failures %d names %v", fix.sup.Phase("weather"), fix.sup.Failures("weather"), fix.reg.Names())
	}
	if len(fix.notes.list()) != before {
		t.Fatal("off notified")
	}
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if !fix.has("local.weather.forecast") || fix.sup.Failures("weather") != 0 || fix.sup.Phase("weather") != PhaseServing {
		t.Fatalf("after on phase %s failures %d names %v", fix.sup.Phase("weather"), fix.sup.Failures("weather"), fix.reg.Names())
	}
	if len(fix.notes.list()) != 1 {
		t.Fatalf("notes %d", len(fix.notes.list()))
	}
}

func TestReinstallStartsFromZero(t *testing.T) {
	var calls atomic.Int32
	fix := newFixture(t, func(ctx context.Context, opt host.Options) (Instance, error) {
		if calls.Add(1) <= 3 {
			return nil, errors.New("start failed")
		}
		h := commandtest.NewHandler("local.weather.forecast")
		cmd, err := opt.Core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := opt.Registry.Register(cmd); err != nil {
			return nil, err
		}
		return &fakeInst{lost: make(chan struct{}), ctx: ctx}, nil
	}, nil)
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if fix.sup.Phase("weather") != PhaseFailed {
		t.Fatalf("phase %s", fix.sup.Phase("weather"))
	}
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if fix.sup.Phase("weather") != PhaseServing || fix.sup.Failures("weather") != 0 || !fix.has("local.weather.forecast") {
		t.Fatalf("phase %s failures %d names %v", fix.sup.Phase("weather"), fix.sup.Failures("weather"), fix.reg.Names())
	}
	if len(fix.notes.list()) != 1 {
		t.Fatalf("notes %d", len(fix.notes.list()))
	}
}

func TestShutdownDoesNotNotify(t *testing.T) {
	var mu sync.Mutex
	var inst *fakeInst
	fix := newFixture(t, func(ctx context.Context, _ host.Options) (Instance, error) {
		created := &fakeInst{lost: make(chan struct{}), ctx: ctx}
		mu.Lock()
		inst = created
		mu.Unlock()
		return created, nil
	}, nil)
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if err := fix.sup.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	closed := inst.closed.Load()
	cancelled := inst.ctx.Err() != nil
	mu.Unlock()
	if !closed || !cancelled {
		t.Fatalf("closed %v cancelled %v", closed, cancelled)
	}
	if len(fix.notes.list()) != 0 {
		t.Fatal("shutdown notified")
	}
}

func TestLostInstanceCountsWhenRestartFails(t *testing.T) {
	var mu sync.Mutex
	var inst *fakeInst
	var calls atomic.Int32
	fix := newFixture(t, func(ctx context.Context, _ host.Options) (Instance, error) {
		if calls.Add(1) > 1 {
			return nil, errors.New("start failed")
		}
		created := &fakeInst{lost: make(chan struct{}), ctx: ctx}
		mu.Lock()
		inst = created
		mu.Unlock()
		return created, nil
	}, nil)
	fix.register("local.weather.forecast")
	ready := make(chan struct{}, 1)
	fix.notes.on = func() { ready <- struct{}{} }
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	inst.crash()
	mu.Unlock()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatalf("phase %s failures %d", fix.sup.Phase("weather"), fix.sup.Failures("weather"))
	}
	if fix.has("local.weather.forecast") || len(fix.notes.list()) != 1 || calls.Load() != 3 {
		t.Fatalf("names %v notes %d calls %d", fix.reg.Names(), len(fix.notes.list()), calls.Load())
	}
}

func TestThreeLossesStopAfterSuccessfulRestarts(t *testing.T) {
	var calls atomic.Int32
	fix := newFixture(t, func(ctx context.Context, opt host.Options) (Instance, error) {
		calls.Add(1)
		opt.Registry.UnregisterPrefix("local." + opt.ID)
		h := commandtest.NewHandler("local." + opt.ID + ".forecast")
		cmd, err := opt.Core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := opt.Registry.Register(cmd); err != nil {
			return nil, err
		}
		return &fakeInst{lost: make(chan struct{}), ctx: ctx}, nil
	}, nil)
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if fix.sup.Phase("weather") != PhaseServing {
			t.Fatalf("phase %s before loss %d", fix.sup.Phase("weather"), i+1)
		}
		fix.sup.Loss("weather")
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			failed := fix.sup.Phase("weather") == PhaseFailed
			restarted := fix.sup.Phase("weather") == PhaseServing &&
				fix.sup.Failures("weather") == i+1 &&
				fix.has("local.weather.forecast") &&
				int(calls.Load()) >= i+2
			if failed || restarted {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if fix.sup.Phase("weather") == PhaseFailed {
			if i != 2 {
				t.Fatalf("failed on loss %d", i+1)
			}
			break
		}
		if fix.sup.Failures("weather") != i+1 {
			t.Fatalf("failures %d after loss %d", fix.sup.Failures("weather"), i+1)
		}
	}
	notes := fix.notes.list()
	if fix.sup.Phase("weather") != PhaseFailed || fix.has("local.weather.forecast") || calls.Load() != 3 {
		t.Fatalf("phase %s names %v calls %d", fix.sup.Phase("weather"), fix.reg.Names(), calls.Load())
	}
	if len(notes) != 1 || notes[0].Code != ports.NotifyPluginFailed || len(notes[0].Params) != 1 || notes[0].Params["id"] != "weather" {
		t.Fatalf("notes %+v", notes)
	}
}

func (f *fakeInst) crash() { close(f.lost) }

func TestShutdownDuringStartDoesNotNotify(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	fix := newFixture(t, func(ctx context.Context, _ host.Options) (Instance, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-started
		if err := fix.sup.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	<-done
	if len(fix.notes.list()) != 0 || fix.sup.Phase("weather") == PhaseFailed {
		t.Fatalf("phase %s notes %d", fix.sup.Phase("weather"), len(fix.notes.list()))
	}
}

func TestShutdownDuringWaitDoesNotNotify(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	fix := newFixture(t, func(context.Context, host.Options) (Instance, error) {
		return nil, errors.New("start failed")
	}, func(ctx context.Context, _ int) error {
		once.Do(func() { close(entered) })
		<-ctx.Done()
		return ctx.Err()
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-entered
		if err := fix.sup.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	<-done
	if len(fix.notes.list()) != 0 {
		t.Fatal("wait cancellation notified")
	}
}

func TestNotifyErrorLeavesToolsUnregistered(t *testing.T) {
	fix := newFixture(t, func(context.Context, host.Options) (Instance, error) {
		return nil, errors.New("start failed")
	}, nil)
	fix.notes.err = errors.New("notify failed")
	fix.register("local.weather.forecast")
	if err := fix.sup.On(context.Background(), fix.opt("weather")); err != nil {
		t.Fatal(err)
	}
	if fix.has("local.weather.forecast") || len(fix.notes.list()) != 1 {
		t.Fatalf("names %v notes %d", fix.reg.Names(), len(fix.notes.list()))
	}
}

func TestNilNotifierStillUnregisters(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	reg := registry.New()
	sup, err := New(Deps{
		Registry: reg,
		Run: func(context.Context, host.Options) (Instance, error) {
			return nil, errors.New("start failed")
		},
		Wait: func(context.Context, int) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Shutdown(context.Background()) })
	h := commandtest.NewHandler("local.weather.forecast")
	cmd, err := env.Core.Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(cmd); err != nil {
		t.Fatal(err)
	}
	if err := sup.On(context.Background(), host.Options{ID: "weather", Registry: reg, Core: env.Core}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(reg.Names(), "local.weather.forecast") {
		t.Fatal("tools stayed registered")
	}
}

func TestOnWhileServingDoesNotRestart(t *testing.T) {
	var calls atomic.Int32
	fix := newFixture(t, func(ctx context.Context, _ host.Options) (Instance, error) {
		calls.Add(1)
		return &fakeInst{lost: make(chan struct{}), ctx: ctx}, nil
	}, nil)
	opt := fix.opt("weather")
	if err := fix.sup.On(context.Background(), opt); err != nil {
		t.Fatal(err)
	}
	if err := fix.sup.On(context.Background(), opt); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || fix.sup.Phase("weather") != PhaseServing {
		t.Fatalf("calls %d phase %s", calls.Load(), fix.sup.Phase("weather"))
	}
}

func TestRejectsMissingDeps(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("nil registry accepted")
	}
	fix := newFixture(t, func(context.Context, host.Options) (Instance, error) {
		return nil, errors.New("start failed")
	}, nil)
	if err := fix.sup.On(context.Background(), host.Options{}); err == nil {
		t.Fatal("empty id accepted")
	}
	if err := fix.sup.Off(context.Background(), "missing"); err != nil {
		t.Fatal(err)
	}
	if fix.sup.Failures("missing") != 0 || fix.sup.Phase("missing") != PhaseStopped {
		t.Fatal("unknown plugin")
	}
	fix.sup.Loss("missing")
}

type failLinker struct{ n atomic.Int32 }

func (f *failLinker) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	f.n.Add(1)
	return nil, errors.New("compile failed")
}

func TestDefaultRunnerUsesHostStart(t *testing.T) {
	linker := &failLinker{}
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	reg := registry.New()
	notes := &noteLog{}
	sup, err := New(Deps{
		Registry: reg,
		Notifier: notes,
		Linker:   linker,
		Wait:     func(context.Context, int) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Shutdown(context.Background()) })
	err = sup.On(context.Background(), host.Options{
		ID: "weather", WASM: []byte{0}, Registry: reg, Core: env.Core,
	})
	if err != nil {
		t.Fatal(err)
	}
	if linker.n.Load() != 3 || sup.Phase("weather") != PhaseFailed || len(notes.list()) != 1 {
		t.Fatalf("compiles %d phase %s notes %d", linker.n.Load(), sup.Phase("weather"), len(notes.list()))
	}
}

func TestDefaultWaitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, attempt := range []int{1, 2, 4} {
		if err := defaultWait(ctx, attempt); !errors.Is(err, context.Canceled) {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}
	if delay(1) != 200*time.Millisecond || delay(2) != 400*time.Millisecond || delay(3) != 800*time.Millisecond {
		t.Fatalf("delays %s %s %s", delay(1), delay(2), delay(3))
	}
}

type closeFunc func(context.Context) error

func (f closeFunc) Close(ctx context.Context) error { return f(ctx) }

func TestHostedClose(t *testing.T) {
	h := &hosted{lost: make(chan struct{}), p: closeFunc(func(context.Context) error {
		return errors.New("close failed")
	})}
	err := h.Close(context.Background())
	if err == nil || !strings.Contains(err.Error(), "close failed") {
		t.Fatalf("close error %v", err)
	}
	select {
	case <-h.Lost():
		t.Fatal("lost closed")
	default:
	}
	h.p = closeFunc(func(context.Context) error { return nil })
	if err := h.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}
