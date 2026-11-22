package mcpclient

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Clock gives the time and the restart delays; tests replace it.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Deps are the Manager's dependencies.
type Deps struct {
	Core     *command.Core      // wraps every tool in a Command
	Registry *registry.Registry // where the tools are offered
	Secrets  ports.Secrets      // secret variables of the servers
	Dial     Dialer             // nil: Dial (subprocess or Streamable HTTP)
	Clock    Clock              // nil: the system clock
	Changed  func()             // the status of a server changed; nil: nothing
}

func (d *Deps) changed() {
	if d.Changed != nil {
		d.Changed()
	}
}

// Manager runs the MCP servers of the settings. Each one is supervised on
// its own: a server that fails does not touch the others.
type Manager struct {
	deps Deps

	apply   sync.Mutex // serialises Start, Apply and Stop
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex // guards servers and order
	servers map[string]*supervisor
	order   []string
}

// New creates the Manager; nothing runs before Start.
func New(d Deps) *Manager {
	if d.Dial == nil {
		d.Dial = Dial
	}
	if d.Clock == nil {
		d.Clock = systemClock{}
	}
	return &Manager{deps: d, servers: map[string]*supervisor{}}
}

// Start starts the enabled servers. The servers run until Stop or the end
// of ctx.
func (m *Manager) Start(ctx context.Context, servers []ports.MCPServerConfig) {
	m.apply.Lock()
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.apply.Unlock()
	m.Apply(servers)
}

// Apply applies the servers of new settings at once: a new or changed
// server is (re)started, a disabled or removed one is stopped, the others
// are left running.
func (m *Manager) Apply(servers []ports.MCPServerConfig) {
	m.apply.Lock()
	defer m.apply.Unlock()
	if m.ctx == nil {
		return
	}
	wanted := map[string]bool{}
	order := make([]string, 0, len(servers))
	for _, cfg := range servers {
		wanted[cfg.ID] = true
		order = append(order, cfg.ID)
		m.mu.Lock()
		cur := m.servers[cfg.ID]
		m.mu.Unlock()
		if cur != nil && reflect.DeepEqual(cur.cfg, cfg) {
			continue
		}
		if cur != nil {
			cur.stop()
		}
		next := newSupervisor(cfg.Clone(), &m.deps)
		m.mu.Lock()
		m.servers[cfg.ID] = next
		m.mu.Unlock()
		if cfg.Enabled {
			next.start(m.ctx)
		}
	}
	m.mu.Lock()
	var gone []*supervisor
	for id, s := range m.servers {
		if !wanted[id] {
			gone = append(gone, s)
			delete(m.servers, id)
		}
	}
	m.order = order
	m.mu.Unlock()
	for _, s := range gone {
		s.stop()
	}
	m.deps.changed()
}

// Servers returns the status of every server, in the order of the settings.
func (m *Manager) Servers() []Status {
	m.mu.Lock()
	sups := make([]*supervisor, 0, len(m.order))
	for _, id := range m.order {
		if s := m.servers[id]; s != nil {
			sups = append(sups, s)
		}
	}
	m.mu.Unlock()
	out := make([]Status, 0, len(sups))
	for _, s := range sups {
		out = append(out, s.snapshot())
	}
	return out
}

// Stop stops every server and removes their tools.
func (m *Manager) Stop() {
	m.apply.Lock()
	defer m.apply.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Lock()
	sups := make([]*supervisor, 0, len(m.servers))
	for _, s := range m.servers {
		sups = append(sups, s)
	}
	m.mu.Unlock()
	for _, s := range sups {
		s.stop()
	}
}
