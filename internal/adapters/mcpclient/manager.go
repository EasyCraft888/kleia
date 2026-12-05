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
	After(delay time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time                             { return time.Now() }
func (systemClock) After(delay time.Duration) <-chan time.Time { return time.After(delay) }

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

func (dependencies *Deps) changed() {
	if dependencies.Changed != nil {
		dependencies.Changed()
	}
}

// Manager runs the MCP servers of the settings. Each one is supervised on
// its own: a server that fails does not touch the others.
type Manager struct {
	dependencies Deps

	apply   sync.Mutex // serialises Start, Apply and Stop
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex // guards servers and order
	servers map[string]*supervisor
	order   []string
	signing map[string]*signing // sign-ins in progress, by server
}

// New creates the Manager; nothing runs before Start.
func New(dependencies Deps) *Manager {
	if dependencies.Dial == nil {
		dependencies.Dial = Dial
	}
	if dependencies.Clock == nil {
		dependencies.Clock = systemClock{}
	}
	return &Manager{dependencies: dependencies, servers: map[string]*supervisor{}, signing: map[string]*signing{}}
}

// Start starts the enabled servers, but for one under a reserved id. The servers run until Stop or the end
// of ctx.
func (manager *Manager) Start(ctx context.Context, servers []ports.MCPServerConfig) {
	manager.apply.Lock()
	manager.ctx, manager.cancel = context.WithCancel(ctx)
	manager.apply.Unlock()
	manager.Apply(servers)
}

// Apply applies the servers of new settings at once: a new or changed
// server is (re)started, a disabled or removed one is stopped, the others
// are left running.
func (manager *Manager) Apply(servers []ports.MCPServerConfig) {
	manager.apply.Lock()
	defer manager.apply.Unlock()
	if manager.ctx == nil {
		return
	}
	wanted := map[string]bool{}
	order := make([]string, 0, len(servers))
	for _, config := range servers {
		wanted[config.ID] = true
		order = append(order, config.ID)
		manager.mu.Lock()
		current := manager.servers[config.ID]
		manager.mu.Unlock()
		if current != nil && reflect.DeepEqual(current.config, config) {
			continue
		}
		if current != nil {
			current.stop()
		}
		next := newSupervisor(config.Clone(), &manager.dependencies)
		manager.mu.Lock()
		manager.servers[config.ID] = next
		manager.mu.Unlock()
		if next.startable() {
			next.start(manager.ctx)
		}
	}
	manager.mu.Lock()
	var gone []*supervisor
	for id, supervisor := range manager.servers {
		if !wanted[id] {
			gone = append(gone, supervisor)
			delete(manager.servers, id)
		}
	}
	manager.order = order
	manager.mu.Unlock()
	for _, supervisor := range gone {
		supervisor.stop()
	}
	manager.dependencies.changed()
}

// Servers returns the status of every server, in the order of the settings.
func (manager *Manager) Servers() []Status {
	manager.mu.Lock()
	supervisors := make([]*supervisor, 0, len(manager.order))
	for _, id := range manager.order {
		if supervisor := manager.servers[id]; supervisor != nil {
			supervisors = append(supervisors, supervisor)
		}
	}
	manager.mu.Unlock()
	out := make([]Status, 0, len(supervisors))
	for _, supervisor := range supervisors {
		out = append(out, supervisor.snapshot())
	}
	return out
}

// SignIn signs the OAuth server id in (ADR 0044): the consent page opens
// in the browser, and once the session is in the keychain the server
// restarts with it. A sign-in already in progress for the server is
// cancelled. The error is coded: mcp.sign_in_denied, mcp.sign_in_timeout,
// mcp.sign_in_cancelled, mcp.oauth_unsupported or mcp.sign_in_failed.
func (manager *Manager) SignIn(ctx context.Context, id string) error {
	config, ok := manager.config(id)
	if !ok {
		return fmt.Errorf("mcp: %w", errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if !config.OAuth() {
		return fmt.Errorf("mcp: %w", errcode.New(errcode.MCPInvalidServer, "field", "auth"))
	}
	ctx, cancel := context.WithCancel(ctx)
	mine := &signing{cancel: cancel}
	manager.mu.Lock()
	if previous := manager.signing[id]; previous != nil {
		previous.cancel()
	}
	manager.signing[id] = mine
	manager.mu.Unlock()
	defer func() {
		cancel()
		manager.mu.Lock()
		if manager.signing[id] == mine {
			delete(manager.signing, id)
		}
		manager.mu.Unlock()
	}()
	if err := manager.dependencies.signIn(ctx, config); err != nil {
		return signInError(id, err)
	}
	manager.restart(id)
	return nil
}

// signing is a sign-in in progress.
type signing struct{ cancel context.CancelFunc }

// CancelSignIn cancels the sign-in in progress for the server, if any.
func (manager *Manager) CancelSignIn(id string) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if signing := manager.signing[id]; signing != nil {
		signing.cancel()
	}
}

// SignOut removes the OAuth session of the server from the keychain and
// restarts it: it then waits for a sign-in.
func (manager *Manager) SignOut(ctx context.Context, id string) error {
	if manager.dependencies.Secrets == nil {
		return errors.New("mcp: no keychain")
	}
	if err := deleteSession(ctx, manager.dependencies.Secrets, id); err != nil {
		return err
	}
	manager.restart(id)
	return nil
}

func (manager *Manager) config(id string) (ports.MCPServerConfig, bool) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	supervisor := manager.servers[id]
	if supervisor == nil {
		return ports.MCPServerConfig{}, false
	}
	return supervisor.config.Clone(), true
}

// restart starts the server again with the same settings, if it runs.
func (manager *Manager) restart(id string) {
	manager.apply.Lock()
	defer manager.apply.Unlock()
	manager.mu.Lock()
	current := manager.servers[id]
	manager.mu.Unlock()
	if current == nil || manager.ctx == nil {
		return
	}
	current.stop()
	next := newSupervisor(current.config.Clone(), &manager.dependencies)
	manager.mu.Lock()
	manager.servers[id] = next
	manager.mu.Unlock()
	if next.startable() {
		next.start(manager.ctx)
	}
	manager.dependencies.changed()
}

// Stop stops every server and removes their tools.
func (manager *Manager) Stop() {
	manager.apply.Lock()
	defer manager.apply.Unlock()
	if manager.cancel != nil {
		manager.cancel()
	}
	manager.mu.Lock()
	supervisors := make([]*supervisor, 0, len(manager.servers))
	for _, supervisor := range manager.servers {
		supervisors = append(supervisors, supervisor)
	}
	manager.mu.Unlock()
	for _, supervisor := range supervisors {
		supervisor.stop()
	}
}
