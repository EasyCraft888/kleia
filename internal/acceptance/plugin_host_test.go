package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// hostWorld starts one Wasm plugin through the real host adapter and drives
// it with registry.Execute. exchanges counts guest entries after start.
type hostWorld struct {
	id          string
	wasm        []byte
	caps        []string
	moduleTools []string
	rules       []ports.PermissionRule
	reg         *registry.Registry
	core        *command.Core
	journal     *commandtest.Journal
	plugin      *host.Plugin
	handlers    map[string]*commandtest.Handler
	started     bool
	startErr    error
	result      command.Result
	callErr     error
	exchanges   int
	before      int
}

func (hw *hostWorld) setGuest(id, kind, tool string, caps, accepted []string) error {
	wasm, err := guestWASM(kind, tool)
	if err != nil {
		return err
	}
	hw.id = id
	hw.wasm = wasm
	hw.caps = caps
	hw.moduleTools = accepted
	return nil
}

func (hw *hostWorld) allow(tool string, level ports.PermissionLevel) {
	hw.rules = append(hw.rules, ports.PermissionRule{Pattern: tool, Level: level})
}

func (hw *hostWorld) ensure() error {
	if hw.core != nil {
		return nil
	}
	p, err := policy.New(hw.rules)
	if err != nil {
		return err
	}
	log := &commandtest.Log{}
	hw.journal = &commandtest.Journal{Log: log}
	core, err := command.NewCore(command.Deps{
		Policy:   p,
		Approver: &commandtest.Approver{Log: log},
		Journal:  hw.journal,
	})
	if err != nil {
		return err
	}
	hw.core = core
	hw.reg = registry.New()
	if hw.handlers == nil {
		hw.handlers = map[string]*commandtest.Handler{}
	}
	return nil
}

func (hw *hostWorld) register(name string) error {
	if err := hw.ensure(); err != nil {
		return err
	}
	h := commandtest.NewHandler(name)
	hw.handlers[name] = h
	cmd, err := hw.core.Wrap(h)
	if err != nil {
		return err
	}
	return hw.reg.Register(cmd)
}

func (hw *hostWorld) start() error {
	if hw.started {
		return hw.startErr
	}
	hw.started = true
	if err := hw.ensure(); err != nil {
		hw.startErr = err
		return err
	}
	p, err := host.Start(context.Background(), countingHost{inner: wasmhost.NewHost(), n: &hw.exchanges}, host.Options{
		ID:           hw.id,
		WASM:         hw.wasm,
		Capabilities: hw.caps,
		ModuleTools:  hw.moduleTools,
		Registry:     hw.reg,
		Core:         hw.core,
	})
	hw.plugin = p
	hw.startErr = err
	return err
}

func (hw *hostWorld) call(name, agent string) error {
	if err := hw.start(); err != nil {
		return err
	}
	hw.before = hw.exchanges
	inv := command.Invocation{}
	if agent != "" {
		inv.Chain = []ports.Caller{{Kind: ports.CallerAgent, ID: agent}}
	}
	res, err := hw.reg.Execute(context.Background(), inv, ports.ToolCall{
		Name: name,
		Args: json.RawMessage(`{}`),
	})
	hw.result = res
	hw.callErr = err
	return nil
}

func (hw *hostWorld) journalEntry(tool, decision, outcome string) error {
	wantD := map[string]ports.DecisionKind{
		"forbidden": ports.DecisionForbidden,
		"auto":      ports.DecisionAuto,
	}[decision]
	wantO := map[string]ports.Outcome{
		"not_run": ports.OutcomeNotRun,
		"success": ports.OutcomeSuccess,
	}[outcome]
	for _, e := range hw.journal.Entries() {
		if e.Tool == tool && e.Decision == wantD && e.Outcome == wantO {
			return nil
		}
	}
	return fmt.Errorf("journal has %s, want %s %s %s", formatEntries(hw.journal.Entries()), tool, decision, outcome)
}

func (hw *hostWorld) chain(tool string) ([]ports.Caller, error) {
	var found []ports.Caller
	seen := false
	for _, e := range hw.journal.Entries() {
		if e.Tool == tool {
			found = e.Chain
			seen = true
		}
	}
	if !seen {
		return nil, fmt.Errorf("no journal entry for %s (%s)", tool, formatEntries(hw.journal.Entries()))
	}
	return found, nil
}

func formatEntries(entries []ports.JournalEntry) string {
	if len(entries) == 0 {
		return "nothing"
	}
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.Tool + " " + string(e.Decision) + " " + string(e.Outcome)
	}
	return strings.Join(parts, "; ")
}

type countingHost struct {
	inner ports.WasmHost
	n     *int
}

func (h countingHost) Compile(ctx context.Context, wasm []byte, limit uint64) (ports.WasmHostModule, error) {
	mod, err := h.inner.Compile(ctx, wasm, limit)
	if err != nil {
		return nil, err
	}
	return countingModule{inner: mod, n: h.n}, nil
}

type countingModule struct {
	inner ports.WasmHostModule
	n     *int
}

func (m countingModule) Instantiate(ctx context.Context, spec ports.WasmGuestSpec) (ports.WasmGuest, error) {
	g, err := m.inner.Instantiate(ctx, spec)
	if err != nil {
		return nil, err
	}
	return countingGuest{inner: g, n: m.n}, nil
}

func (m countingModule) Close(ctx context.Context) error { return m.inner.Close(ctx) }

type countingGuest struct {
	inner ports.WasmGuest
	n     *int
}

func (g countingGuest) Exchange(ctx context.Context, request []byte) ([]byte, error) {
	*g.n++
	return g.inner.Exchange(ctx, request)
}

func (g countingGuest) Close(ctx context.Context) error { return g.inner.Close(ctx) }

func unresolved(err error) error {
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		return fmt.Errorf("start error %w, want an unresolved import", err)
	}
	return nil
}
