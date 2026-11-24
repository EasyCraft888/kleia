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
	d := MinBackoff
	for range attempt {
		d *= 2
		if d >= MaxBackoff {
			return MaxBackoff
		}
	}
	return d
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
	cfg    ports.MCPServerConfig
	deps   *Deps
	cancel context.CancelFunc
	done   chan struct{}
	resync chan struct{}

	mu     sync.Mutex
	status Status
	owned  bool // the server's tools are in the registry (prefix checked)
}

func newSupervisor(cfg ports.MCPServerConfig, deps *Deps) *supervisor {
	s := &supervisor{cfg: cfg, deps: deps, resync: make(chan struct{}, 1)}
	s.status = Status{Config: cfg.Clone(), State: StateDisabled}
	return s
}

func (s *supervisor) snapshot() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.Config = st.Config.Clone()
	st.Tools = slices.Clone(st.Tools)
	return st
}

func (s *supervisor) set(state State, err *errcode.Error, tools []Tool) {
	s.mu.Lock()
	s.status.State, s.status.Error, s.status.Tools = state, err, tools
	s.mu.Unlock()
	s.deps.changed()
}

// start runs the server until stop.
func (s *supervisor) start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel, s.done = cancel, make(chan struct{})
	s.set(StateStarting, nil, nil)
	go func() {
		defer close(s.done)
		s.loop(ctx)
	}()
}

// stop ends the server and waits for its tools to be removed.
func (s *supervisor) stop() {
	if s.cancel == nil {
		return
	}
	s.cancel()
	<-s.done
	s.cancel = nil
}

func (s *supervisor) loop(ctx context.Context) {
	attempt := 0
	for {
		up := s.deps.Clock.Now()
		err := s.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errSignInRequired) {
			<-ctx.Done() // a sign-in restarts the server
			return
		}
		if errors.Is(err, errCrashed) && s.deps.Clock.Now().Sub(up) >= MaxBackoff {
			attempt = 0
		}
		select {
		case <-s.deps.Clock.After(Backoff(attempt)):
			attempt++
			s.set(StateStarting, nil, nil)
		case <-ctx.Done():
			return
		}
	}
}

var errCrashed = errors.New("mcp: crashed")

// session connects once and serves until the connection ends. Its status is
// set on the way out: failed or crashed, tools removed.
func (s *supervisor) session(ctx context.Context) error {
	id := s.cfg.ID
	cs, code, err := s.connect(ctx)
	if err != nil {
		switch {
		case ctx.Err() != nil:
		case errors.Is(err, errSignInRequired):
			s.set(StateSignInRequired, errcode.Wrap(errcode.MCPSignInRequired, err, "id", id), nil)
		default:
			slog.Warn("mcp server did not start", "server", id, "err", err)
			s.set(StateFailed, errcode.Wrap(code, err, "id", id), nil)
		}
		return err
	}
	closed := make(chan struct{})
	go func() {
		_ = cs.Wait()
		close(closed)
	}()
	defer s.release()
	if err := s.sync(ctx, cs); err != nil {
		_ = cs.Close()
		slog.Warn("mcp server tools unavailable", "server", id, "err", err)
		coded, ok := errcode.As(err)
		if !ok {
			coded = errcode.Wrap(errcode.MCPHandshakeFailed, err, "id", id)
		}
		s.set(StateFailed, coded, nil)
		return err
	}
	for {
		select {
		case <-ctx.Done():
			_ = cs.Close()
			return fmt.Errorf("mcp: %s: %w", id, ctx.Err())
		case <-closed:
			s.release()
			s.set(StateCrashed, errcode.New(errcode.MCPCrashed, "id", id), nil)
			return errCrashed
		case <-s.resync:
			if err := s.sync(ctx, cs); err != nil {
				slog.Warn("mcp server tool list failed", "server", id, "err", err)
			}
		}
	}
}

func (s *supervisor) connect(ctx context.Context) (*mcp.ClientSession, errcode.Code, error) {
	endpoint, err := endpointOf(ctx, s.cfg, s.deps.Secrets)
	if err != nil {
		return nil, errcode.MCPStartFailed, err
	}
	if s.cfg.OAuth() {
		if endpoint.OAuth, err = s.deps.sessionHandler(ctx, s.cfg.ID); err != nil {
			return nil, errcode.MCPSignInRequired, fmt.Errorf("mcp: %s: %w", s.cfg.ID, err)
		}
	}
	transport, err := s.deps.Dial(ctx, endpoint)
	if err != nil {
		return nil, errcode.MCPStartFailed, fmt.Errorf("mcp: %s: %w", s.cfg.ID, err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kleia", Version: "0"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			select {
			case s.resync <- struct{}{}:
			default:
			}
		},
	})
	hctx, cancel := context.WithTimeout(ctx, HandshakeTimeout)
	defer cancel()
	cs, err := client.Connect(hctx, transport, nil)
	switch {
	case errors.Is(err, errSignInRequired):
		return nil, errcode.MCPSignInRequired, fmt.Errorf("mcp: %s: %w", s.cfg.ID, err)
	case errors.Is(err, errStart):
		return nil, errcode.MCPStartFailed, fmt.Errorf("mcp: %s: %w", s.cfg.ID, err)
	case err != nil:
		return nil, errcode.MCPHandshakeFailed, fmt.Errorf("mcp: %s: %w", s.cfg.ID, err)
	}
	return cs, "", nil
}

// endpointOf reads the secret variables of a server from the keychain.
func endpointOf(ctx context.Context, cfg ports.MCPServerConfig, secrets ports.Secrets) (Endpoint, error) {
	e := Endpoint{Config: cfg, Env: map[string]string{}, Headers: map[string]string{}}
	read := func(kind string, vars []ports.MCPVariable, into map[string]string) error {
		for _, v := range vars {
			value := v.Value
			if v.Secret {
				var err error
				if secrets == nil {
					return errors.New("mcp: no keychain")
				}
				if value, err = secrets.Get(ctx, ports.MCPSecretRef(cfg.ID, kind, v.Name)); err != nil {
					return fmt.Errorf("mcp: secret %s %s: %w", kind, v.Name, err)
				}
			}
			into[v.Name] = value
		}
		return nil
	}
	if err := read(ports.MCPEnvKind, cfg.Env, e.Env); err != nil {
		return e, err
	}
	return e, read(ports.MCPHeaderKind, cfg.Headers, e.Headers)
}

// sync lists the server's tools and replaces its tools in the registry. A
// call in flight keeps the Command it started with.
func (s *supervisor) sync(ctx context.Context, cs *mcp.ClientSession) error {
	lctx, cancel := context.WithTimeout(ctx, HandshakeTimeout)
	defer cancel()
	var listed []*mcp.Tool
	for t, err := range cs.Tools(lctx, nil) {
		if err != nil {
			return fmt.Errorf("mcp: tools/list: %w", err)
		}
		listed = append(listed, t)
	}
	cmds, tools := s.commands(cs, listed)
	id := s.cfg.ID
	if !s.owned {
		if foreign := s.foreign(); foreign != "" {
			return fmt.Errorf("mcp: %s: %w", id, errcode.New(errcode.MCPNameCollision, "tool", foreign, "id", id))
		}
	}
	s.deps.Registry.UnregisterPrefix(id)
	s.owned = true
	if err := s.deps.Registry.Register(cmds...); err != nil {
		return fmt.Errorf("mcp: %s: %w", id, err)
	}
	s.set(StateRunning, nil, tools)
	return nil
}

// foreign returns a tool of the registry that uses the server's prefix
// before the server registers anything: a module's (an MCP server named
// "files"…). The server is then refused, and its prefix never removed.
func (s *supervisor) foreign() string {
	for _, name := range s.deps.Registry.Names() {
		if strings.HasPrefix(name, s.cfg.ID+".") {
			return name
		}
	}
	return ""
}

// release removes the server's tools from the registry, if it owns them.
func (s *supervisor) release() {
	if s.owned {
		s.deps.Registry.UnregisterPrefix(s.cfg.ID)
		s.owned = false
	}
}

// commands wraps the tools, in the order of their names. A tool the core
// cannot take, or whose name is taken, is skipped with its code.
func (s *supervisor) commands(cs *mcp.ClientSession, listed []*mcp.Tool) ([]*command.Command, []Tool) {
	slices.SortFunc(listed, func(a, b *mcp.Tool) int { return strings.Compare(a.Name, b.Name) })
	var cmds []*command.Command
	tools := make([]Tool, 0, len(listed))
	taken := map[string]bool{}
	for _, t := range listed {
		name, ok := ToolName(s.cfg.ID, t.Name)
		tool := Tool{Server: t.Name, Name: name, Description: t.Description}
		switch {
		case !ok:
			tool.Error = errcode.New(errcode.MCPInvalidToolName)
		case taken[name]:
			tool.Error = errcode.New(errcode.MCPNameCollision, "tool", t.Name)
		default:
			cmd, err := s.wrap(cs, t, name)
			if err != nil {
				tool.Error = errcode.Wrap(errcode.MCPInvalidSchema, err, "tool", t.Name)
				break
			}
			taken[name] = true
			cmds = append(cmds, cmd)
		}
		tools = append(tools, tool)
	}
	return cmds, tools
}

func (s *supervisor) wrap(cs *mcp.ClientSession, t *mcp.Tool, name string) (*command.Command, error) {
	schema, err := json.Marshal(t.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: schema: %w", t.Name, err)
	}
	cmd, err := s.deps.Core.Wrap(&toolHandler{
		session: cs,
		tool:    t.Name,
		spec:    command.Spec{Name: name, Description: t.Description, InputSchema: schema},
	})
	if err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	return cmd, nil
}
