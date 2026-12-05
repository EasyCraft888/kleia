package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Backoff bounds: the delay before a restart doubles from MinBackoff after
// each failure, up to MaxBackoff. A connection that stayed up MaxBackoff
// starts the sequence again.
const (
	MinBackoff = time.Second
	MaxBackoff = 60 * time.Second
)

// HandshakeTimeout bounds the start of a server: handshake and tool list.
const HandshakeTimeout = 30 * time.Second

// Backoff is the delay before the restart that follows the attempt-th
// consecutive failure (0: the first).
func Backoff(attempt int) time.Duration {
	delay := MinBackoff
	for range attempt {
		delay *= 2
		if delay >= MaxBackoff {
			return MaxBackoff
		}
	}
	return delay
}

// State is the state of a server.
type State string

// States of a server.
const (
	StateDisabled State = "disabled"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateFailed   State = "failed"  // could not start; retried after a delay
	StateCrashed  State = "crashed" // stopped while running; restarted after a delay
	// StateSignInRequired: an OAuth server without a valid session; it
	// waits for the user to sign in, without retrying (ADR 0044).
	StateSignInRequired State = "sign_in_required"
)

// Tool is a tool of a server, registered or skipped.
type Tool struct {
	Server      string         // name on the server
	Name        string         // name in the registry, "<server>.<tool>"
	Description string         //
	Error       *errcode.Error // why it is skipped; nil: registered
}

// Status is the state of a server, as the settings show it.
type Status struct {
	Config ports.MCPServerConfig
	State  State
	Error  *errcode.Error // why it is down
	Tools  []Tool
}

// supervisor runs one server: start, tools, crash, restart.
type supervisor struct {
	config       ports.MCPServerConfig
	dependencies *Deps
	cancel       context.CancelFunc
	done         chan struct{}
	resync       chan struct{}

	mu     sync.Mutex
	status Status
	owned  bool // the server's tools are in the registry (prefix checked)
}

func newSupervisor(config ports.MCPServerConfig, dependencies *Deps) *supervisor {
	supervisor := &supervisor{config: config, dependencies: dependencies, resync: make(chan struct{}, 1)}
	supervisor.status = Status{Config: config.Clone(), State: StateDisabled}
	if ports.ReservedServerID(config.ID) {
		supervisor.status.Error = errcode.New(errcode.MCPReservedID, "id", config.ID)
	}
	return supervisor
}

// startable tells whether the server is to run: enabled, and not under the
// id of a built-in module. A file saved before the ids were reserved keeps
// such a server as written, never started (ADR 0099, K-13): its status
// says why, until the user renames it.
func (supervisor *supervisor) startable() bool {
	return supervisor.config.Enabled && !ports.ReservedServerID(supervisor.config.ID)
}

func (supervisor *supervisor) snapshot() Status {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	status := supervisor.status
	status.Config = status.Config.Clone()
	status.Tools = slices.Clone(status.Tools)
	return status
}

func (supervisor *supervisor) set(state State, err *errcode.Error, tools []Tool) {
	supervisor.mu.Lock()
	supervisor.status.State, supervisor.status.Error, supervisor.status.Tools = state, err, tools
	supervisor.mu.Unlock()
	supervisor.dependencies.changed()
}

// start runs the server until stop.
func (supervisor *supervisor) start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	supervisor.cancel, supervisor.done = cancel, make(chan struct{})
	supervisor.set(StateStarting, nil, nil)
	go func() {
		defer close(supervisor.done)
		supervisor.loop(ctx)
	}()
}

// stop ends the server and waits for its tools to be removed.
func (supervisor *supervisor) stop() {
	if supervisor.cancel == nil {
		return
	}
	supervisor.cancel()
	<-supervisor.done
	supervisor.cancel = nil
}

func (supervisor *supervisor) loop(ctx context.Context) {
	attempt := 0
	for {
		started := supervisor.dependencies.Clock.Now()
		err := supervisor.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errSignInRequired) {
			<-ctx.Done() // a sign-in restarts the server
			return
		}
		if errors.Is(err, errCrashed) && supervisor.dependencies.Clock.Now().Sub(started) >= MaxBackoff {
			attempt = 0
		}
		select {
		case <-supervisor.dependencies.Clock.After(Backoff(attempt)):
			attempt++
			supervisor.set(StateStarting, nil, nil)
		case <-ctx.Done():
			return
		}
	}
}

var errCrashed = errors.New("mcp: crashed")

// session connects once and serves until the connection ends. Its status is
// set on the way out: failed or crashed, tools removed.
func (supervisor *supervisor) session(ctx context.Context) error {
	id := supervisor.config.ID
	session, code, err := supervisor.connect(ctx)
	if err != nil {
		switch {
		case ctx.Err() != nil:
		case errors.Is(err, errSignInRequired):
			supervisor.set(StateSignInRequired, errcode.Wrap(errcode.MCPSignInRequired, err, "id", id), nil)
		default:
			slog.Warn("mcp server did not start", "server", id, "err", err)
			supervisor.set(StateFailed, errcode.Wrap(code, err, "id", id), nil)
		}
		return err
	}
	closed := make(chan struct{})
	go func() {
		_ = session.Wait()
		close(closed)
	}()
	defer supervisor.release()
	if err := supervisor.sync(ctx, session); err != nil {
		_ = session.Close()
		slog.Warn("mcp server tools unavailable", "server", id, "err", err)
		coded, ok := errcode.As(err)
		if !ok {
			coded = errcode.Wrap(errcode.MCPHandshakeFailed, err, "id", id)
		}
		supervisor.set(StateFailed, coded, nil)
		return err
	}
	for {
		select {
		case <-ctx.Done():
			_ = session.Close()
			return fmt.Errorf("mcp: %s: %w", id, ctx.Err())
		case <-closed:
			supervisor.release()
			supervisor.set(StateCrashed, errcode.New(errcode.MCPCrashed, "id", id), nil)
			return errCrashed
		case <-supervisor.resync:
			if err := supervisor.sync(ctx, session); err != nil {
				slog.Warn("mcp server tool list failed", "server", id, "err", err)
			}
		}
	}
}

func (supervisor *supervisor) connect(ctx context.Context) (*mcp.ClientSession, errcode.Code, error) {
	endpoint, err := endpointOf(ctx, supervisor.config, supervisor.dependencies.Secrets)
	if err != nil {
		return nil, errcode.MCPStartFailed, err
	}
	if supervisor.config.OAuth() {
		if endpoint.OAuth, err = supervisor.dependencies.sessionHandler(ctx, supervisor.config.ID); err != nil {
			return nil, errcode.MCPSignInRequired, fmt.Errorf("mcp: %s: %w", supervisor.config.ID, err)
		}
	}
	transport, err := supervisor.dependencies.Dial(ctx, endpoint)
	if err != nil {
		return nil, errcode.MCPStartFailed, fmt.Errorf("mcp: %s: %w", supervisor.config.ID, err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kleia", Version: "0"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			select {
			case supervisor.resync <- struct{}{}:
			default:
			}
		},
	})
	handshakeCtx, cancel := context.WithTimeout(ctx, HandshakeTimeout)
	defer cancel()
	session, err := client.Connect(handshakeCtx, transport, nil)
	switch {
	case errors.Is(err, errSignInRequired):
		return nil, errcode.MCPSignInRequired, fmt.Errorf("mcp: %s: %w", supervisor.config.ID, err)
	case errors.Is(err, errStart):
		return nil, errcode.MCPStartFailed, fmt.Errorf("mcp: %s: %w", supervisor.config.ID, err)
	case err != nil:
		return nil, errcode.MCPHandshakeFailed, fmt.Errorf("mcp: %s: %w", supervisor.config.ID, err)
	}
	return session, "", nil
}

// endpointOf reads the secret variables of a server from the keychain.
func endpointOf(ctx context.Context, config ports.MCPServerConfig, secrets ports.Secrets) (Endpoint, error) {
	endpoint := Endpoint{Config: config, Env: map[string]string{}, Headers: map[string]string{}}
	read := func(kind string, variables []ports.MCPVariable, into map[string]string) error {
		for _, variable := range variables {
			value := variable.Value
			if variable.Secret {
				var err error
				if secrets == nil {
					return errors.New("mcp: no keychain")
				}
				if value, err = secrets.Get(ctx, ports.MCPSecretRef(config.ID, kind, variable.Name)); err != nil {
					return fmt.Errorf("mcp: secret %s %s: %w", kind, variable.Name, err)
				}
			}
			into[variable.Name] = value
		}
		return nil
	}
	if err := read(ports.MCPEnvKind, config.Env, endpoint.Env); err != nil {
		return endpoint, err
	}
	return endpoint, read(ports.MCPHeaderKind, config.Headers, endpoint.Headers)
}

// sync lists the server's tools and replaces its tools in the registry. A
// call in flight keeps the Command it started with.
func (supervisor *supervisor) sync(ctx context.Context, session *mcp.ClientSession) error {
	listCtx, cancel := context.WithTimeout(ctx, HandshakeTimeout)
	defer cancel()
	var listed []*mcp.Tool
	for tool, err := range session.Tools(listCtx, nil) {
		if err != nil {
			return fmt.Errorf("mcp: tools/list: %w", err)
		}
		listed = append(listed, tool)
	}
	commands, tools := supervisor.commands(session, listed)
	id := supervisor.config.ID
	if !supervisor.owned {
		if foreign := supervisor.foreign(); foreign != "" {
			return fmt.Errorf("mcp: %s: %w", id, errcode.New(errcode.MCPNameCollision, "tool", foreign, "id", id))
		}
	}
	supervisor.dependencies.Registry.UnregisterPrefix(id)
	supervisor.owned = true
	if err := supervisor.dependencies.Registry.Register(commands...); err != nil {
		return fmt.Errorf("mcp: %s: %w", id, err)
	}
	supervisor.set(StateRunning, nil, tools)
	return nil
}

// foreign returns a tool of the registry that uses the server's prefix
// before the server registers anything: a module's (an MCP server named
// "files"…). The server is then refused, and its prefix never removed.
func (supervisor *supervisor) foreign() string {
	for _, name := range supervisor.dependencies.Registry.Names() {
		if strings.HasPrefix(name, supervisor.config.ID+".") {
			return name
		}
	}
	return ""
}

// release removes the server's tools from the registry, if it owns them.
func (supervisor *supervisor) release() {
	if supervisor.owned {
		supervisor.dependencies.Registry.UnregisterPrefix(supervisor.config.ID)
		supervisor.owned = false
	}
}

// commands wraps the tools, in the order of their names. A tool the core
// cannot take, or whose name is taken, is skipped with its code.
func (supervisor *supervisor) commands(session *mcp.ClientSession, listed []*mcp.Tool) ([]*command.Command, []Tool) {
	slices.SortFunc(listed, func(left, right *mcp.Tool) int { return strings.Compare(left.Name, right.Name) })
	var commands []*command.Command
	tools := make([]Tool, 0, len(listed))
	taken := map[string]bool{}
	for _, listedTool := range listed {
		name, ok := ToolName(supervisor.config.ID, listedTool.Name)
		tool := Tool{Server: listedTool.Name, Name: name, Description: listedTool.Description}
		switch {
		case !ok:
			tool.Error = errcode.New(errcode.MCPInvalidToolName)
		case taken[name]:
			tool.Error = errcode.New(errcode.MCPNameCollision, "tool", listedTool.Name)
		default:
			toolCommand, err := supervisor.wrap(session, listedTool, name)
			if err != nil {
				tool.Error = errcode.Wrap(errcode.MCPInvalidSchema, err, "tool", listedTool.Name)
				break
			}
			taken[name] = true
			commands = append(commands, toolCommand)
		}
		tools = append(tools, tool)
	}
	return commands, tools
}

func (supervisor *supervisor) wrap(session *mcp.ClientSession, tool *mcp.Tool, name string) (*command.Command, error) {
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: schema: %w", tool.Name, err)
	}
	toolCommand, err := supervisor.dependencies.Core.Wrap(&toolHandler{
		session: session,
		tool:    tool.Name,
		spec:    command.Spec{Name: name, Description: tool.Description, InputSchema: schema},
	})
	if err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	return toolCommand, nil
}
