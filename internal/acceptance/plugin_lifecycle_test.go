package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/plugins/lifecycle"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// startMode is how the fake runner answers host.Start.
type startMode int

const (
	modeAlwaysFail startMode = iota
	modeFailThree
	modeServe
)

// lifeWorld drives the plugin supervisor with a fake runner. The runner
// does not compile wasm and its wait returns immediately.
type lifeWorld struct {
	reg    *registry.Registry
	core   *command.Core
	notes  *noteLog
	script *lifeScript
	sup    *lifecycle.Supervisor
	tool   string
}

type lifeScript struct {
	mu    sync.Mutex
	mode  startMode
	calls int
	inst  *fakeInst
	world *lifeWorld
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

type noteLog struct {
	mu    sync.Mutex
	items []ports.Notification
}

func (n *noteLog) Notify(_ context.Context, note ports.Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, note)
	return nil
}

func (n *noteLog) list() []ports.Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]ports.Notification, len(n.items))
	copy(out, n.items)
	return out
}

func (s *lifeScript) run(ctx context.Context, opt host.Options) (lifecycle.Instance, error) {
	s.mu.Lock()
	s.calls++
	n := s.calls
	mode := s.mode
	s.mu.Unlock()
	if mode == modeAlwaysFail || (mode == modeFailThree && n <= 3) {
		return nil, errors.New("start failed")
	}
	if err := s.world.addTool(opt, s.world.tool); err != nil {
		return nil, err
	}
	inst := &fakeInst{lost: make(chan struct{}), ctx: ctx}
	s.mu.Lock()
	s.inst = inst
	s.mu.Unlock()
	return inst, nil
}

func (s *lifeScript) instance() *fakeInst {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inst
}

func (lw *lifeWorld) ensure(mode startMode) error {
	if lw.sup == nil {
		pol, err := policy.New([]ports.PermissionRule{{Pattern: "*", Level: ports.LevelAuto}})
		if err != nil {
			return err
		}
		log := &commandtest.Log{}
		core, err := command.NewCore(command.Deps{
			Policy:   pol,
			Approver: &commandtest.Approver{Log: log},
			Journal:  &commandtest.Journal{Log: log},
		})
		if err != nil {
			return err
		}
		lw.core = core
		lw.reg = registry.New()
		lw.notes = &noteLog{}
		lw.script = &lifeScript{world: lw}
		sup, err := lifecycle.New(lifecycle.Deps{
			Registry: lw.reg,
			Notifier: lw.notes,
			Run:      lw.script.run,
			Wait:     func(context.Context, int) error { return nil },
		})
		if err != nil {
			return err
		}
		lw.sup = sup
	}
	lw.script.mu.Lock()
	lw.script.mode = mode
	lw.script.mu.Unlock()
	return nil
}

func (lw *lifeWorld) opt(id string) host.Options {
	return host.Options{ID: id, WASM: []byte("wasm"), Registry: lw.reg, Core: lw.core}
}

func (lw *lifeWorld) addTool(opt host.Options, name string) error {
	if opt.Core == nil {
		opt.Core = lw.core
	}
	if opt.Registry == nil {
		opt.Registry = lw.reg
	}
	h := commandtest.NewHandler(name)
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, errors.New("guest failed")
	}
	cmd, err := opt.Core.Wrap(h)
	if err != nil {
		return err
	}
	return opt.Registry.Register(cmd)
}

func (lw *lifeWorld) registered(name string) bool {
	return slices.Contains(lw.reg.Names(), name)
}

func (lw *lifeWorld) failsToStart(id string) error {
	if id == "" {
		return errors.New("plugin id is required")
	}
	return lw.ensure(modeAlwaysFail)
}

func (lw *lifeWorld) running(id, tool string) error {
	if err := lw.ensure(modeServe); err != nil {
		return err
	}
	lw.tool = tool
	return lw.sup.On(context.Background(), lw.opt(id))
}

func (lw *lifeWorld) hasFailed(id string) error {
	if err := lw.ensure(modeFailThree); err != nil {
		return err
	}
	lw.tool = "local." + id + ".forecast"
	if err := lw.addTool(host.Options{Core: lw.core, Registry: lw.reg}, lw.tool); err != nil {
		return err
	}
	if err := lw.sup.On(context.Background(), lw.opt(id)); err != nil {
		return err
	}
	if lw.sup.Phase(id) != lifecycle.PhaseFailed {
		return fmt.Errorf("phase %s, want failed", lw.sup.Phase(id))
	}
	return nil
}

func (lw *lifeWorld) turnOn(id string) error {
	if lw.sup == nil {
		return errors.New("supervisor is not set")
	}
	return lw.sup.On(context.Background(), lw.opt(id))
}

func (lw *lifeWorld) turnOff(id string) error {
	return lw.sup.Off(context.Background(), id)
}

func (lw *lifeWorld) lose(id string) error {
	lw.sup.Loss(id)
	return nil
}

func (lw *lifeWorld) shutdown() error {
	return lw.sup.Shutdown(context.Background())
}

func (lw *lifeWorld) guestError(name string) error {
	res, err := lw.reg.Execute(context.Background(), command.Invocation{}, ports.ToolCall{
		Name: name,
		Args: json.RawMessage(`{}`),
	})
	if err != nil {
		return err
	}
	if res.Status != command.StatusFailed {
		return fmt.Errorf("guest status %s", res.Status)
	}
	inst := lw.script.instance()
	if inst == nil || inst.closed.Load() {
		return errors.New("instance is not up")
	}
	return nil
}

func (lw *lifeWorld) putTool(name string) error {
	return lw.addTool(host.Options{Core: lw.core, Registry: lw.reg}, name)
}

func (lw *lifeWorld) toolIs(name string) error {
	if !lw.registered(name) {
		return fmt.Errorf("%s missing from %v", name, lw.reg.Names())
	}
	return nil
}

func (lw *lifeWorld) toolIsNot(name string) error {
	if lw.registered(name) {
		return fmt.Errorf("%s still registered", name)
	}
	return nil
}

func (lw *lifeWorld) notifiedOnce(code, id string) error {
	var matched []ports.Notification
	for _, note := range lw.notes.list() {
		if note.Code == code {
			matched = append(matched, note)
		}
	}
	if len(matched) != 1 {
		return fmt.Errorf("%d %s notifications, want 1", len(matched), code)
	}
	if len(matched[0].Params) != 1 || matched[0].Params["id"] != id {
		return fmt.Errorf("params %v, want id=%s only", matched[0].Params, id)
	}
	return nil
}

func (lw *lifeWorld) notNotified(code string) error {
	for _, note := range lw.notes.list() {
		if note.Code == code {
			return fmt.Errorf("notification %s was sent", code)
		}
	}
	return nil
}

func (lw *lifeWorld) noFailures(id string) error {
	if n := lw.sup.Failures(id); n != 0 {
		return fmt.Errorf("%d start failures", n)
	}
	if lw.sup.Phase(id) != lifecycle.PhaseServing {
		return fmt.Errorf("phase %s", lw.sup.Phase(id))
	}
	return nil
}

func (lw *lifeWorld) stopped(id string) error {
	if lw.sup.Phase(id) != lifecycle.PhaseStopped {
		return fmt.Errorf("phase %s", lw.sup.Phase(id))
	}
	if n := lw.sup.Failures(id); n != 0 {
		return fmt.Errorf("%d start failures", n)
	}
	return nil
}

func (lw *lifeWorld) closed(id string) error {
	inst := lw.script.instance()
	if inst == nil {
		return fmt.Errorf("plugin %s has no instance", id)
	}
	if !inst.closed.Load() {
		return errors.New("instance was not closed")
	}
	if inst.ctx.Err() == nil {
		return errors.New("instance context was not cancelled")
	}
	return nil
}

func registerLifecycle(sc *godog.ScenarioContext, current func() *lifeWorld) {
	step(sc, `^the plugin "([^"]*)" fails to start$`, func(id string) error {
		return current().failsToStart(id)
	})
	step(sc, `^the registry has the tool "([^"]*)"$`, func(name string) error {
		return current().putTool(name)
	})
	step(sc, `^the plugin "([^"]*)" is turned on$`, func(id string) error {
		return current().turnOn(id)
	})
	step(sc, `^the tool "([^"]*)" is not registered$`, func(name string) error {
		return current().toolIsNot(name)
	})
	step(sc, `^the tool "([^"]*)" is registered$`, func(name string) error {
		return current().toolIs(name)
	})
	step(sc, `^the notification "([^"]*)" was sent once for "([^"]*)"$`, func(code, id string) error {
		return current().notifiedOnce(code, id)
	})
	step(sc, `^the plugin "([^"]*)" loses its instance$`, func(id string) error {
		return current().lose(id)
	})
	step(sc, `^the plugin "([^"]*)" is running with the tool "([^"]*)"$`, func(id, tool string) error {
		return current().running(id, tool)
	})
	step(sc, `^the guest tool "([^"]*)" returns an error$`, func(name string) error {
		return current().guestError(name)
	})
	step(sc, `^the plugin "([^"]*)" has no start failures$`, func(id string) error {
		return current().noFailures(id)
	})
	step(sc, `^the plugin "([^"]*)" has failed$`, func(id string) error {
		return current().hasFailed(id)
	})
	step(sc, `^the plugin "([^"]*)" is turned off$`, func(id string) error {
		return current().turnOff(id)
	})
	step(sc, `^the plugin "([^"]*)" is stopped$`, func(id string) error {
		return current().stopped(id)
	})
	step(sc, `^the supervisor shuts down$`, func() error {
		return current().shutdown()
	})
	step(sc, `^the notification "([^"]*)" was not sent$`, func(code string) error {
		return current().notNotified(code)
	})
	step(sc, `^the plugin "([^"]*)" instance is closed$`, func(id string) error {
		return current().closed(id)
	})
}
