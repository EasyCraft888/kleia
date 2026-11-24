package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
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
	Secrets  SecretStore        // secret variables and OAuth sessions of the servers
	Open     func(string) error // opens a sign-in page in the system browser
	// HTTPClient reaches the authorization servers; nil: http.DefaultClient.
	HTTPClient *http.Client
	// KleiaClients are Kleia's own OAuth clients, by server URL, for the
	// servers that let no client register itself (ADR 0049); nil: none.
	KleiaClients KleiaClients
	// OwnClientPort is the redirect port of a sign-in with the user's own
	// client or one of Kleia's; 0: OwnClientPort.
	OwnClientPort int
	// SignInTimeout bounds a sign-in; 0: oauthloopback.Timeout.
	SignInTimeout time.Duration
	Dial          Dialer // nil: Dial (subprocess or Streamable HTTP)
	Clock         Clock  // nil: the system clock
	Changed       func() // the status of a server changed; nil: nothing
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
	signing map[string]*signing // sign-ins in progress, by server
}

// New creates the Manager; nothing runs before Start.
func New(d Deps) *Manager {
	if d.Dial == nil {
		d.Dial = Dial
	}
	if d.Clock == nil {
		d.Clock = systemClock{}
	}
	return &Manager{deps: d, servers: map[string]*supervisor{}, signing: map[string]*signing{}}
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

// SignIn signs the OAuth server id in (ADR 0044): the consent page opens
// in the browser, and once the session is in the keychain the server
// restarts with it. A sign-in already in progress for the server is
// cancelled. The error is coded: mcp.sign_in_denied, mcp.sign_in_timeout,
// mcp.sign_in_cancelled, mcp.oauth_unsupported or mcp.sign_in_failed.
func (m *Manager) SignIn(ctx context.Context, id string) error {
	cfg, ok := m.config(id)
	if !ok {
		return fmt.Errorf("mcp: %w", errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if !cfg.OAuth() {
		return fmt.Errorf("mcp: %w", errcode.New(errcode.MCPInvalidServer, "field", "auth"))
	}
	ctx, cancel := context.WithCancel(ctx)
	mine := &signing{cancel: cancel}
	m.mu.Lock()
	if prev := m.signing[id]; prev != nil {
		prev.cancel()
	}
	m.signing[id] = mine
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		if m.signing[id] == mine {
			delete(m.signing, id)
		}
		m.mu.Unlock()
	}()
	if err := m.deps.signIn(ctx, cfg); err != nil {
		return signInError(id, err)
	}
	m.restart(id)
	return nil
}

// signing is a sign-in in progress.
type signing struct{ cancel context.CancelFunc }

// CancelSignIn cancels the sign-in in progress for the server, if any.
func (m *Manager) CancelSignIn(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.signing[id]; s != nil {
		s.cancel()
	}
}

// SignOut removes the OAuth session of the server from the keychain and
// restarts it: it then waits for a sign-in.
func (m *Manager) SignOut(ctx context.Context, id string) error {
	if m.deps.Secrets == nil {
		return errors.New("mcp: no keychain")
	}
	if err := deleteSession(ctx, m.deps.Secrets, id); err != nil {
		return err
	}
	m.restart(id)
	return nil
}

func (m *Manager) config(id string) (ports.MCPServerConfig, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.servers[id]
	if s == nil {
		return ports.MCPServerConfig{}, false
	}
	return s.cfg.Clone(), true
}

// restart starts the server again with the same settings, if it runs.
func (m *Manager) restart(id string) {
	m.apply.Lock()
	defer m.apply.Unlock()
	m.mu.Lock()
	cur := m.servers[id]
	m.mu.Unlock()
	if cur == nil || m.ctx == nil {
		return
	}
	cur.stop()
	next := newSupervisor(cur.cfg.Clone(), &m.deps)
	m.mu.Lock()
	m.servers[id] = next
	m.mu.Unlock()
	if next.cfg.Enabled {
		next.start(m.ctx)
	}
	m.deps.changed()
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
