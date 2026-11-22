package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

const failureLimit = 3

// Phases a plugin can be in. Failed is process memory: it is not the
// enabled flag in the configuration.
const (
	PhaseStopped = "stopped"
	PhaseServing = "serving"
	PhaseFailed  = "failed"
)

type phase int

const (
	phaseStopped phase = iota
	phaseStarting
	phaseServing
	phaseFailed
)

// Instance is one serving plugin. Lost closes when that instance is gone.
// A guest error, a trap that leaves the instance callable, a Command
// timeout and a user cancellation must not close it.
type Instance interface {
	Close(ctx context.Context) error
	Lost() <-chan struct{}
}

// Runner starts one instance. The context is cancelled with the attempt.
// A nil Runner calls host.Start.
type Runner func(ctx context.Context, opt host.Options) (Instance, error)

// WaitFunc waits before the next attempt. attempt is the number of
// consecutive failures so far, starting at 1. A non-nil error stops the
// retries and does not notify.
type WaitFunc func(ctx context.Context, attempt int) error

// Deps are the supervisor's dependencies.
type Deps struct {
	// Registry is where plugin tools are removed. It must be the registry
	// the runner registers into.
	Registry *registry.Registry
	// Notifier receives plugin.failed. Nil skips the notification; the
	// tools stay unregistered.
	Notifier ports.Notifier
	// Linker is used only when Run is nil.
	Linker ports.WasmHost
	Run    Runner
	// Wait nil uses the default backoff: 200ms, 400ms, then 800ms.
	Wait WaitFunc
}

// Supervisor restarts a plugin when its instance is lost and stops it
// after three consecutive failures to reach a serving instance (ADR 0011).
type Supervisor struct {
	reg      *registry.Registry
	notifier ports.Notifier
	linker   ports.WasmHost
	run      Runner
	wait     WaitFunc

	mu      sync.Mutex
	root    context.Context
	cancel  context.CancelFunc
	plugins map[string]*plugin
}

type plugin struct {
	opt      host.Options
	phase    phase
	failures int
	notified bool
	// fromLoss keeps the failure count across the automatic restart that
	// follows a lost instance. Three losses stop the plugin. On and Off
	// clear it. A start that failed, then succeeded, still resets the count.
	fromLoss bool
	ctrl     *ctrl
}

type ctrl struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	settled chan struct{}
	once    sync.Once
	loss    chan struct{}
	inst    Instance
}

// New builds a supervisor. The failure counter is not loaded from disk.
func New(d Deps) (*Supervisor, error) {
	if d.Registry == nil {
		return nil, errors.New("lifecycle: registry is required")
	}
	root, cancel := context.WithCancel(context.Background())
	wait := d.Wait
	if wait == nil {
		wait = defaultWait
	}
	return &Supervisor{
		reg:      d.Registry,
		notifier: d.Notifier,
		linker:   d.Linker,
		run:      d.Run,
		wait:     wait,
		root:     root,
		cancel:   cancel,
		plugins:  map[string]*plugin{},
	}, nil
}

// On starts the plugin and returns when it is serving or has failed.
// On, after the plugin has failed or been turned off, starts from zero.
// That is also how a reinstall leaves the failed state.
func (s *Supervisor) On(ctx context.Context, opt host.Options) error {
	if opt.ID == "" {
		return errors.New("lifecycle: plugin id is required")
	}
	if opt.Registry == nil {
		opt.Registry = s.reg
	}
	s.mu.Lock()
	if err := s.root.Err(); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("lifecycle: stopped: %w", err)
	}
	p := s.plugins[opt.ID]
	if p != nil && (p.phase == phaseServing || p.phase == phaseStarting) {
		settled := p.ctrl.settled
		s.mu.Unlock()
		return waitSettled(ctx, settled)
	}
	if p == nil {
		p = &plugin{}
		s.plugins[opt.ID] = p
	}
	p.opt = opt
	p.failures = 0
	p.notified = false
	p.fromLoss = false
	p.phase = phaseStarting
	c := newCtrl(s.root)
	p.ctrl = c
	s.mu.Unlock()
	go s.loop(c.ctx, p, c)
	return waitSettled(ctx, c.settled)
}

// Off stops the plugin and clears its failure counter. It does not notify
// and it does not register tools.
func (s *Supervisor) Off(ctx context.Context, id string) error {
	s.mu.Lock()
	p := s.plugins[id]
	if p == nil {
		s.mu.Unlock()
		return nil
	}
	c := p.ctrl
	s.mu.Unlock()
	if err := stopCtrl(ctx, c); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.phase = phaseStopped
	p.failures = 0
	p.notified = false
	p.fromLoss = false
	return nil
}

// Shutdown cancels every instance context and closes the instance.
// It does not notify.
func (s *Supervisor) Shutdown(ctx context.Context) error {
	s.cancel()
	s.mu.Lock()
	ctrls := make([]*ctrl, 0, len(s.plugins))
	for _, p := range s.plugins {
		if p.ctrl != nil {
			ctrls = append(ctrls, p.ctrl)
		}
	}
	s.mu.Unlock()
	for _, c := range ctrls {
		c.cancel()
		select {
		case <-c.done:
		case <-ctx.Done():
			return fmt.Errorf("lifecycle: shutdown: %w", ctx.Err())
		}
	}
	return nil
}

// Loss reports that the serving instance is gone. A loss while the plugin
// is failed or stopped does not notify.
func (s *Supervisor) Loss(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plugins[id]
	if p == nil || p.phase != phaseServing || p.ctrl == nil {
		return
	}
	select {
	case p.ctrl.loss <- struct{}{}:
	default:
	}
}

// Failures is the number of consecutive failures to reach a serving
// instance. A completed start resets it.
func (s *Supervisor) Failures(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plugins[id]
	if p == nil {
		return 0
	}
	return p.failures
}

// Phase reports stopped, serving or failed. An unknown plugin is stopped.
func (s *Supervisor) Phase(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plugins[id]
	if p == nil {
		return PhaseStopped
	}
	switch p.phase {
	case phaseServing:
		return PhaseServing
	case phaseFailed:
		return PhaseFailed
	case phaseStarting:
		return "starting"
	default:
		return PhaseStopped
	}
}

func newCtrl(root context.Context) *ctrl {
	ctx, cancel := context.WithCancel(root)
	return &ctrl{
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
		settled: make(chan struct{}),
		loss:    make(chan struct{}, 1),
	}
}

func (c *ctrl) settle() {
	c.once.Do(func() { close(c.settled) })
}

func waitSettled(ctx context.Context, settled <-chan struct{}) error {
	select {
	case <-settled:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("lifecycle: start: %w", ctx.Err())
	}
}

func stopCtrl(ctx context.Context, c *ctrl) error {
	if c == nil {
		return nil
	}
	c.cancel()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("lifecycle: stop: %w", ctx.Err())
	}
}

func (s *Supervisor) loop(ctx context.Context, p *plugin, c *ctrl) {
	defer close(c.done)
	defer c.settle()
	defer s.closeInst(c)
	for {
		if ctx.Err() != nil {
			s.markStopped(p)
			return
		}
		if !s.attempt(ctx, p, c) {
			return
		}
	}
}

func (s *Supervisor) attempt(ctx context.Context, p *plugin, c *ctrl) bool {
	instCtx, instCancel := context.WithCancel(ctx)
	defer instCancel()
	inst, err := s.spawn(instCtx, p.opt)
	if err != nil || inst == nil {
		if ctx.Err() != nil {
			s.markStopped(p)
			return false
		}
		if s.fail(ctx, p) {
			return false
		}
		return s.pause(ctx, p)
	}
	s.mu.Lock()
	if p.fromLoss {
		p.fromLoss = false
	} else {
		p.failures = 0
	}
	p.phase = phaseServing
	c.inst = inst
	s.mu.Unlock()
	c.settle()
	select {
	case <-ctx.Done():
		s.markStopped(p)
		return false
	case <-inst.Lost():
		return s.onLoss(ctx, p, c)
	case <-c.loss:
		return s.onLoss(ctx, p, c)
	}
}

func (s *Supervisor) onLoss(ctx context.Context, p *plugin, c *ctrl) bool {
	if ctx.Err() != nil {
		s.markStopped(p)
		return false
	}
	s.closeInst(c)
	s.mu.Lock()
	p.fromLoss = true
	s.mu.Unlock()
	if s.fail(ctx, p) {
		return false
	}
	return s.pause(ctx, p)
}

// fail records one loss. It reports whether the loop must stop.
func (s *Supervisor) fail(ctx context.Context, p *plugin) bool {
	if ctx.Err() != nil {
		s.markStopped(p)
		return true
	}
	s.mu.Lock()
	p.failures++
	if p.failures < failureLimit {
		s.mu.Unlock()
		return false
	}
	id := p.opt.ID
	reg := p.opt.Registry
	p.phase = phaseFailed
	notify := !p.notified
	p.notified = true
	s.mu.Unlock()
	if reg != nil {
		reg.UnregisterPrefix(toolPrefix(id))
	}
	if notify && s.notifier != nil {
		// A notification error does not put the tools back.
		_ = s.notifier.Notify(ctx, ports.Notification{
			Source: "plugin",
			Code:   ports.NotifyPluginFailed,
			Params: map[string]string{"id": id},
		})
	}
	return true
}

func (s *Supervisor) pause(ctx context.Context, p *plugin) bool {
	s.mu.Lock()
	n := p.failures
	s.mu.Unlock()
	if err := s.wait(ctx, n); err != nil {
		s.markStopped(p)
		return false
	}
	return true
}

func (s *Supervisor) markStopped(p *plugin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.phase != phaseFailed {
		p.phase = phaseStopped
	}
}

func (s *Supervisor) closeInst(c *ctrl) {
	s.mu.Lock()
	inst := c.inst
	c.inst = nil
	s.mu.Unlock()
	if inst != nil {
		_ = inst.Close(context.Background())
	}
}

func (s *Supervisor) spawn(ctx context.Context, opt host.Options) (Instance, error) {
	if s.run != nil {
		inst, err := s.run(ctx, opt)
		if err != nil {
			return nil, fmt.Errorf("lifecycle: start: %w", err)
		}
		return inst, nil
	}
	p, err := host.Start(ctx, s.linker, opt)
	if err != nil {
		return nil, fmt.Errorf("lifecycle: start: %w", err)
	}
	return &hosted{p: p, lost: make(chan struct{})}, nil
}

// toolPrefix is the prefix host.Plugin.Close passes to UnregisterPrefix.
// It is "local.<id>", never the bare prefix "local".
func toolPrefix(id string) string {
	return "local." + id
}

// instanceCloser is the part of a host plugin the supervisor releases.
type instanceCloser interface {
	Close(ctx context.Context) error
}

// hosted is the instance host.Start returns. The wasm host does not report
// a closed guest: Lost stays open until the supervisor closes the instance.
// Start failures still count, because host.Start returns an error.
type hosted struct {
	p    instanceCloser
	lost chan struct{}
}

func (h *hosted) Close(ctx context.Context) error {
	if err := h.p.Close(ctx); err != nil {
		return fmt.Errorf("lifecycle: close: %w", err)
	}
	return nil
}

func (h *hosted) Lost() <-chan struct{} { return h.lost }

func delay(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 200 * time.Millisecond
	case 2:
		return 400 * time.Millisecond
	default:
		return 800 * time.Millisecond
	}
}

func defaultWait(ctx context.Context, attempt int) error {
	timer := time.NewTimer(delay(attempt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("lifecycle: wait: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
