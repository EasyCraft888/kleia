package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Registry is the tool registry. It is safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	commands map[string]*command.Command
}

// New creates an empty registry.
func New() *Registry {
	return &Registry{commands: make(map[string]*command.Command)}
}

// Register adds commands. The addition is atomic: if a command is invalid or
// a name already exists, none is added.
func (r *Registry) Register(cmds ...*command.Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch := make(map[string]bool, len(cmds))
	for _, cmd := range cmds {
		if !cmd.Valid() {
			return errors.New("registry: command not built by the core")
		}
		name := cmd.Name()
		if _, exists := r.commands[name]; exists || batch[name] {
			return fmt.Errorf("registry: tool %q is already registered", name)
		}
		batch[name] = true
	}
	for _, cmd := range cmds {
		r.commands[cmd.Name()] = cmd
	}
	return nil
}

// UnregisterPrefix removes all the tools of a module or a plugin (prefix
// "docker" for docker.list_containers...). It returns the number of tools
// removed.
func (r *Registry) UnregisterPrefix(prefix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for name := range r.commands {
		if strings.HasPrefix(name, prefix+".") {
			delete(r.commands, name)
			n++
		}
	}
	return n
}

// Tools returns the list of tools to offer the model of the conversation
// conv ("" for none), sorted by name. Tools forbidden by the user's rules or
// by the conversation's own are excluded (ADR 0069). The specifications are
// read outside the lock: the description of a command.Describer may itself
// read the registry (Offered).
func (r *Registry) Tools(ctx context.Context, conv ports.ConversationID) []ports.ToolSpec {
	cmds := r.offered(ctx, conv)
	tools := make([]ports.ToolSpec, 0, len(cmds))
	for _, cmd := range cmds {
		tools = append(tools, cmd.Spec().ToolSpec())
	}
	slices.SortFunc(tools, func(a, b ports.ToolSpec) int { return strings.Compare(a.Name, b.Name) })
	return tools
}

// Offered returns the names of the tools Tools offers, sorted, without
// reading their specifications.
func (r *Registry) Offered(ctx context.Context, conv ports.ConversationID) []string {
	cmds := r.offered(ctx, conv)
	names := make([]string, 0, len(cmds))
	for _, cmd := range cmds {
		names = append(names, cmd.Name())
	}
	slices.Sort(names)
	return names
}

// offered are the commands not forbidden in the conversation, minus those
// only plugins may call (ADR 0074). The conversation's rules are read
// outside the lock.
func (r *Registry) offered(ctx context.Context, conv ports.ConversationID) []*command.Command {
	r.mu.RLock()
	cmds := make([]*command.Command, 0, len(r.commands))
	for _, cmd := range r.commands {
		if !pluginsOnly(cmd) {
			cmds = append(cmds, cmd)
		}
	}
	r.mu.RUnlock()
	return command.Allowed(ctx, conv, cmds)
}

// pluginsOnly reports a tool only other plugins may call. The visibility is
// fixed at Wrap: no description is read.
func pluginsOnly(cmd *command.Command) bool {
	return cmd.Visibility() == command.VisibilityPlugins
}

// hidden reports a tool the direct caller may not see: a plugins-only tool
// to anyone but a plugin, and a plugin tool for the model only to a plugin,
// so an allowed set gone stale never reaches a tool no longer exported.
func hidden(cmd *command.Command, chain []ports.Caller) bool {
	if !pluginCaller(chain) {
		return pluginsOnly(cmd)
	}
	return cmd.Visibility() == command.VisibilityAgent && strings.HasPrefix(cmd.Name(), "local.")
}

// pluginCaller reports whether the direct caller of the chain is a plugin.
func pluginCaller(chain []ports.Caller) bool {
	return len(chain) > 0 && chain[len(chain)-1].Kind == ports.CallerPlugin
}

func unknownTool(name string) command.Result {
	return command.Result{
		Status:   command.StatusUnknownTool,
		Decision: ports.DecisionNone,
		Note:     fmt.Sprintf("unknown tool: %s", name),
	}
}

// Names returns the names of all registered tools, forbidden ones included,
// sorted.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.commands))
	for name := range r.commands {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Execute runs a tool call from the model through its Command. An unknown
// tool gives an unknown_tool result, returned to the model; a forbidden tool
// is refused by its Command, even if it was never offered. A tool only
// plugins may call is unknown to any other direct caller (ADR 0074).
func (r *Registry) Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error) {
	r.mu.RLock()
	cmd, ok := r.commands[call.Name]
	r.mu.RUnlock()
	if !ok || hidden(cmd, inv.Chain) {
		return unknownTool(call.Name), nil
	}
	res, err := cmd.Execute(ctx, inv, call.Args)
	if err != nil {
		return res, fmt.Errorf("registry: %s: %w", call.Name, err)
	}
	return res, nil
}
