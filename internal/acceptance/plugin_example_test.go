package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/plugins/installer"
	"github.com/easycraft/kleia/internal/plugins/lifecycle"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// exampleWorld installs one zip through the real installer and Wasm host,
// then calls it through the registry. The crash scenario starts that same
// plugin on the supervisor. The default runner does not report a dead
// guest, so the scenario drives Supervisor.Loss.
type exampleWorld struct {
	root      string
	dirs      appdirs.Dirs
	keys      *memStore
	svc       *installer.Service
	reg       *registry.Registry
	core      *command.Core
	journal   *commandtest.Journal
	notes     *noteLog
	sup       *lifecycle.Supervisor
	linker    ports.WasmHost
	source    string
	id        string
	suffix    string
	wasm      []byte
	caps      []string
	modules   []string
	settings  ports.Settings
	handlers  map[string]*commandtest.Handler
	exchanges int
	before    int
	result    command.Result
	callErr   error
}

func (w *exampleWorld) ensure() error {
	if w.svc != nil {
		return nil
	}
	root, err := os.MkdirTemp("", "kleia-example-")
	if err != nil {
		return err
	}
	w.root = root
	w.dirs = appdirs.In(root)
	w.keys = &memStore{}
	pol, err := policy.New(nil)
	if err != nil {
		return err
	}
	log := &commandtest.Log{}
	w.journal = &commandtest.Journal{Log: log}
	core, err := command.NewCore(command.Deps{
		Policy:   pol,
		Approver: &commandtest.Approver{Log: log},
		Journal:  w.journal,
	})
	if err != nil {
		return err
	}
	w.core = core
	w.reg = registry.New()
	w.notes = &noteLog{}
	w.handlers = map[string]*commandtest.Handler{}
	w.linker = countingHost{inner: wasmhost.NewHost(), n: &w.exchanges}
	svc, err := installer.New(installer.Deps{
		Dirs:     w.dirs,
		Keys:     w.keys,
		Host:     w.linker,
		Registry: w.reg,
		Core:     w.core,
	})
	if err != nil {
		return err
	}
	w.svc = svc
	return nil
}

func (w *exampleWorld) build(id, kind, tool string, caps, modules []string) error {
	wasm, err := guestWASM(kind, tool)
	if err != nil {
		return err
	}
	var archive pluginWorld
	archive.baseline()
	archive.id = id
	archive.capabilities = append([]string(nil), caps...)
	archive.moduleTools = append([]string(nil), modules...)
	archive.moduleBody = wasm
	reader, _, err := archive.reader()
	if err != nil {
		return err
	}
	zip, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	dir := filepath.Join(w.root, "picked")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "plugin.zip")
	if err := os.WriteFile(path, zip, 0o600); err != nil {
		return err
	}
	w.source = path
	w.id = id
	w.wasm = wasm
	w.caps = append([]string(nil), caps...)
	w.modules = append([]string(nil), modules...)
	return nil
}

func (w *exampleWorld) exporting(id, tool string) error {
	if err := w.ensure(); err != nil {
		return err
	}
	w.suffix = tool
	return w.build(id, "forecast", tool, nil, nil)
}

func (w *exampleWorld) calling(id, called, accepted string) error {
	if err := w.ensure(); err != nil {
		return err
	}
	w.suffix = "forecast"
	return w.build(id, "call", called, []string{"modules"}, []string{accepted})
}

func (w *exampleWorld) accept() error {
	if _, err := w.svc.Preview(context.Background(), w.source, w.settings); err != nil {
		return err
	}
	next, err := w.svc.Accept(context.Background(), w.settings)
	if err != nil {
		return err
	}
	w.settings = next
	return nil
}

func (w *exampleWorld) level(tool string, lv ports.PermissionLevel) error {
	pol, err := policy.New([]ports.PermissionRule{{Pattern: tool, Level: lv}})
	if err != nil {
		return err
	}
	w.core.SetPolicy(pol)
	return nil
}

func (w *exampleWorld) registerModule(name string) error {
	h := commandtest.NewHandler(name)
	w.handlers[name] = h
	cmd, err := w.core.Wrap(h)
	if err != nil {
		return err
	}
	return w.reg.Register(cmd)
}

func (w *exampleWorld) call(name string) error {
	w.before = w.exchanges
	res, err := w.reg.Execute(context.Background(), command.Invocation{}, ports.ToolCall{
		Name: name,
		Args: json.RawMessage(`{}`),
	})
	w.result = res
	w.callErr = err
	return nil
}

func (w *exampleWorld) text(want string) error {
	if w.callErr != nil {
		return w.callErr
	}
	if w.result.Text() != want {
		return fmt.Errorf("model received %q", w.result.Text())
	}
	return nil
}

func (w *exampleWorld) guestQuiet() error {
	if w.exchanges != w.before {
		return fmt.Errorf("guest was entered %d times", w.exchanges-w.before)
	}
	return nil
}

func (w *exampleWorld) journalEntry(tool, decision, outcome string) error {
	wantD := map[string]ports.DecisionKind{
		"forbidden": ports.DecisionForbidden,
		"auto":      ports.DecisionAuto,
	}[decision]
	wantO := map[string]ports.Outcome{
		"not_run": ports.OutcomeNotRun,
		"success": ports.OutcomeSuccess,
	}[outcome]
	for _, e := range w.journal.Entries() {
		if e.Tool == tool && e.Decision == wantD && e.Outcome == wantO {
			return nil
		}
	}
	return fmt.Errorf("journal has %s, want %s %s %s", formatEntries(w.journal.Entries()), tool, decision, outcome)
}

func (w *exampleWorld) commandQuiet(name string) error {
	if h := w.handlers[name]; h != nil && len(h.Calls()) != 0 {
		return fmt.Errorf("command %s ran", name)
	}
	for _, e := range w.journal.Entries() {
		if e.Tool == name {
			return fmt.Errorf("journal recorded %s", name)
		}
	}
	return nil
}

func (w *exampleWorld) options() host.Options {
	return host.Options{
		ID:           w.id,
		WASM:         w.wasm,
		Capabilities: w.caps,
		ModuleTools:  w.modules,
		Registry:     w.reg,
		Core:         w.core,
	}
}

func (w *exampleWorld) start(id string) error {
	if id != w.id {
		return fmt.Errorf("start %s, installed %s", id, w.id)
	}
	if err := w.svc.Close(context.Background()); err != nil {
		return err
	}
	sup, err := lifecycle.New(lifecycle.Deps{
		Registry: w.reg,
		Notifier: w.notes,
		Linker:   w.linker,
		Wait:     func(context.Context, int) error { return nil },
	})
	if err != nil {
		return err
	}
	w.sup = sup
	if err := sup.On(context.Background(), w.options()); err != nil {
		return err
	}
	if sup.Phase(id) != lifecycle.PhaseServing {
		return fmt.Errorf("phase %s", sup.Phase(id))
	}
	return nil
}

func (w *exampleWorld) wait(done func() bool) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		if done() {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out: phase %s failures %d tools %v", w.sup.Phase(w.id), w.sup.Failures(w.id), w.reg.Names())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *exampleWorld) loseThree(id string) error {
	tool := "local." + id + "." + w.suffix
	for i := 0; i < 3; i++ {
		if w.sup.Phase(id) != lifecycle.PhaseServing {
			return fmt.Errorf("phase %s before loss %d", w.sup.Phase(id), i+1)
		}
		w.sup.Loss(id)
		n := i + 1
		if err := w.wait(func() bool {
			if w.sup.Phase(id) == lifecycle.PhaseFailed {
				return true
			}
			return w.sup.Phase(id) == lifecycle.PhaseServing &&
				w.sup.Failures(id) == n &&
				slices.Contains(w.reg.Names(), tool)
		}); err != nil {
			return err
		}
		if w.sup.Phase(id) == lifecycle.PhaseFailed && i != 2 {
			return fmt.Errorf("failed on loss %d", i+1)
		}
	}
	if w.sup.Phase(id) != lifecycle.PhaseFailed {
		return fmt.Errorf("phase %s after three losses", w.sup.Phase(id))
	}
	return nil
}

func (w *exampleWorld) registered(name string, want bool) error {
	got := slices.Contains(w.reg.Names(), name)
	if got != want {
		return fmt.Errorf("tool %s registered=%v in %v", name, got, w.reg.Names())
	}
	return nil
}

func (w *exampleWorld) notified(code, id string) error {
	var matched []ports.Notification
	for _, note := range w.notes.list() {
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

func (w *exampleWorld) offOn(id string) error {
	if err := w.sup.Off(context.Background(), id); err != nil {
		return err
	}
	if err := w.sup.On(context.Background(), w.options()); err != nil {
		return err
	}
	if w.sup.Phase(id) != lifecycle.PhaseServing {
		return fmt.Errorf("phase %s", w.sup.Phase(id))
	}
	return nil
}

func (w *exampleWorld) close() error {
	var err error
	if w.sup != nil {
		err = w.sup.Shutdown(context.Background())
	}
	if w.svc != nil {
		err = errors.Join(err, w.svc.Close(context.Background()))
	}
	if w.root != "" {
		err = errors.Join(err, os.RemoveAll(w.root))
	}
	return err
}

func registerExample(sc *godog.ScenarioContext, current func() *exampleWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if ew := current(); ew != nil {
			if cerr := ew.close(); err == nil {
				err = cerr
			}
		}
		return ctx, err
	})
	step(sc, `^an example archive "([^"]*)" exporting "([^"]*)"$`, func(id, tool string) error {
		return current().exporting(id, tool)
	})
	step(sc, `^an example archive "([^"]*)" that calls "([^"]*)" and accepts "([^"]*)"$`, func(id, called, accepted string) error {
		return current().calling(id, called, accepted)
	})
	step(sc, `^the user previews and accepts the example$`, func() error {
		return current().accept()
	})
	step(sc, `^the example allows "([^"]*)"$`, func(tool string) error {
		return current().level(tool, ports.LevelAuto)
	})
	step(sc, `^the example forbids "([^"]*)"$`, func(tool string) error {
		return current().level(tool, ports.LevelForbidden)
	})
	step(sc, `^the example registers the module tool "([^"]*)"$`, func(name string) error {
		return current().registerModule(name)
	})
	step(sc, `^the model calls the example tool "([^"]*)"$`, func(name string) error {
		return current().call(name)
	})
	step(sc, `^the example returns "([^"]*)"$`, func(text string) error {
		return current().text(text)
	})
	step(sc, `^the example guest was not entered$`, func() error {
		return current().guestQuiet()
	})
	step(sc, `^the example journal records "([^"]*)" as "([^"]*)" and "([^"]*)"$`, func(tool, decision, outcome string) error {
		return current().journalEntry(tool, decision, outcome)
	})
	step(sc, `^the example command "([^"]*)" did not run$`, func(name string) error {
		return current().commandQuiet(name)
	})
	step(sc, `^the example plugin "([^"]*)" is started$`, func(id string) error {
		return current().start(id)
	})
	step(sc, `^the example plugin "([^"]*)" is lost three times$`, func(id string) error {
		return current().loseThree(id)
	})
	step(sc, `^the example tool "([^"]*)" is not registered$`, func(name string) error {
		return current().registered(name, false)
	})
	step(sc, `^the example tool "([^"]*)" is registered$`, func(name string) error {
		return current().registered(name, true)
	})
	step(sc, `^one "([^"]*)" names only "([^"]*)"$`, func(code, id string) error {
		return current().notified(code, id)
	})
	step(sc, `^the example plugin "([^"]*)" is turned off and on$`, func(id string) error {
		return current().offOn(id)
	})
}
