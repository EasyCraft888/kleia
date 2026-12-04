package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Registry is the tool registry. It is safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	commands map[string]*command.Command
	// declared are the activities of the tools Kleia knows (F1-8),
	// registered now or not: a call of a module switched off still reads as
	// an action in a reopened conversation.
	declared map[string]command.Activity
}

// The format characters an object keeps (F1-8).
const (
	zeroWidthNonJoiner = '\u200c'
	zeroWidthJoiner    = '\u200d'
)

// ObjectLength is the length, in characters, an object is cut to (F1-8).
const ObjectLength = 80

// New creates an empty registry.
func New() *Registry {
	return &Registry{commands: make(map[string]*command.Command), declared: make(map[string]command.Activity)}
}

// Register adds commands. The addition is atomic: if a command is invalid or
// a name already exists, none is added. A command without an activity (an
// MCP server's) forgets the declaration of its name: a server named like a
// built-in module switched off never reads as Kleia's own action (F1-8). A
// built-in module enabled again registers its activities back.
func (r *Registry) Register(cmds ...*command.Command) error {
	// Read before the lock: the description of a command.Describer may
	// itself read the registry.
	activities := activitiesOf(cmds)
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
		if _, declared := activities[cmd.Name()]; !declared {
			delete(r.declared, cmd.Name())
		}
	}
	maps.Copy(r.declared, activities)
	return nil
}

// Declare records how the calls of these tools read in the thread, without
// registering them: the built-in modules declare every tool, enabled or not.
// A tool without an activity is left unknown.
func (r *Registry) Declare(cmds ...*command.Command) {
	activities := activitiesOf(cmds)
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.Copy(r.declared, activities)
}

// activitiesOf are the activities these commands declare, by name. It reads
// their specifications: never under the lock.
func activitiesOf(cmds []*command.Command) map[string]command.Activity {
	activities := make(map[string]command.Activity, len(cmds))
	for _, cmd := range cmds {
		if activity := cmd.Spec().Activity; activity != nil {
			activities[cmd.Name()] = *activity
		}
	}
	return activities
}

// Describe tells whether Kleia knows the tool name and, if so, the object of
// a call with these arguments: the declared argument, a string or strings
// joined with ", ", as one line of plain text with no control or format
// character (a bidi override), cut to ObjectLength characters. Arguments
// that are not a JSON object, or an object of another type, give none.
func (r *Registry) Describe(name string, arguments json.RawMessage) (object string, known bool) {
	r.mu.RLock()
	activity, known := r.declared[name]
	r.mu.RUnlock()
	if !known || activity.Object == "" {
		return "", known
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &values); err != nil {
		return "", true
	}
	return objectText(values[activity.Object]), true
}

// objectText reads a string, or strings joined with ", ", as one line cut to
// ObjectLength characters; anything else reads as "".
func objectText(value json.RawMessage) string {
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		var texts []string
		if err := json.Unmarshal(value, &texts); err != nil {
			return ""
		}
		text = strings.Join(texts, ", ")
	}
	text = strings.Join(strings.Fields(strings.Map(printable, text)), " ")
	if runes := []rune(text); len(runes) > ObjectLength {
		return string(runes[:ObjectLength]) + "…"
	}
	return text
}

// printable turns a line break or a tab into a space, so it still separates
// words, and drops any other control or format character (a bidi embedding,
// override or isolate, a direction mark, a byte order mark, a tag), but the
// zero-width joiner and non-joiner: emoji sequences and Persian or Indic
// scripts need them.
func printable(character rune) rune {
	switch {
	case unicode.IsSpace(character):
		return ' '
	case character == zeroWidthNonJoiner, character == zeroWidthJoiner:
		return character
	case unicode.IsControl(character), unicode.Is(unicode.Cf, character):
		return -1
	default:
		return character
	}
}

// UnregisterPrefix removes all the tools of a module or an MCP server (prefix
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

// offered are the commands not forbidden in the conversation. The
// conversation's rules are read outside the lock.
func (r *Registry) offered(ctx context.Context, conv ports.ConversationID) []*command.Command {
	r.mu.RLock()
	cmds := make([]*command.Command, 0, len(r.commands))
	for _, cmd := range r.commands {
		cmds = append(cmds, cmd)
	}
	r.mu.RUnlock()
	return command.Allowed(ctx, conv, cmds)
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

// TargetKinds returns, for every registered tool, forbidden ones included,
// the kinds of constraints its calls can be bounded by (ADR 0079): a tool
// that declares none has an empty list.
func (r *Registry) TargetKinds() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]string, len(r.commands))
	for name, cmd := range r.commands {
		kinds := []string{}
		for _, k := range cmd.TargetKinds() {
			kinds = append(kinds, string(k))
		}
		out[name] = kinds
	}
	return out
}

// Lookup returns the registered tool named name, exactly, forbidden or not
// (permissions.request, ADR 0079).
func (r *Registry) Lookup(name string) (*command.Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.commands[name]
	return cmd, ok
}

// Execute runs a tool call from the model through its Command. An unknown
// tool gives an unknown_tool result, returned to the model; a forbidden tool
// is refused by its Command, even if it was never offered.
func (r *Registry) Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error) {
	r.mu.RLock()
	cmd, ok := r.commands[call.Name]
	r.mu.RUnlock()
	if !ok {
		return command.Result{
			Status:   command.StatusUnknownTool,
			Decision: ports.DecisionNone,
			Note:     fmt.Sprintf("unknown tool: %s", call.Name),
		}, nil
	}
	res, err := cmd.Execute(ctx, inv, call.Args)
	if err != nil {
		return res, fmt.Errorf("registry: %s: %w", call.Name, err)
	}
	return res, nil
}
