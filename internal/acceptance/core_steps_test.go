package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// The shared world: the core (policy, Command, registry) assembled with the
// commandtest doubles. The steps of the other domains (agent…) use it to run
// real tools through their Command.

// testTimeout is a tool's timeout in the scenarios, short so that "timed
// out" plays fast.
const testTimeout = 100 * time.Millisecond

// coreWorld is the core's state for a scenario.
type coreWorld struct {
	rules    []ports.PermissionRule
	handlers map[string]*commandtest.Handler
	order    []string // tools in declaration order
	log      *commandtest.Log
	approver *commandtest.Approver
	journal  *commandtest.Journal
	// incognito is nil unless a scenario turns incognito on (E15-2).
	incognito ports.Incognito
	// defaults are built-in rules of core tools (corePolicy), permissions
	// the conversations' own rules (ADR 0069); both nil unless a scenario
	// sets them (E26-3).
	defaults    []ports.PermissionRule
	permissions ports.ConversationPermissions
	// grants saves the permissions granted to a conversation, requests
	// registers the core tool permissions.request (E27-4); unset unless a
	// scenario needs them.
	grants   ports.PermissionGrants
	requests bool
	// contaminatedGrants are the dedicated grants of the user's defaults
	// (ADR 0079), in their policy as corePolicy puts them; ownGrants holds
	// those of the conversation "conversation" when no scenario wires the
	// conversations' rules.
	contaminatedGrants []ports.Grant
	ownGrants          *commandtest.Permissions
	// isIncognito tells the incognito conversations (ADR 0036); nil: none.
	isIncognito func(ports.ConversationID) bool
	// targeted are the tools that tell what their calls touch
	// (commandtest.Targeted: "path" as a folder), by name.
	targeted map[string]bool
	// conv is the conversation of the model's calls; "" for "conversation".
	conv ports.ConversationID

	core     *command.Core
	registry *registry.Registry
	buildErr error

	contaminated bool
	// contamination is what the user set about the taint (ADR 0048).
	contamination ports.ContaminationSettings
	result        command.Result
	execErr       error
	called        bool
}

// world is the core of the running scenario. Scenarios run one after the
// other: it is reset before each one.
var world *coreWorld

func newCoreWorld() *coreWorld {
	log := &commandtest.Log{}
	return &coreWorld{
		handlers: make(map[string]*commandtest.Handler),
		log:      log,
		approver: &commandtest.Approver{Log: log},
		journal:  &commandtest.Journal{Log: log},
	}
}

// build assembles the core at the first action, once the rules and the tools
// are declared.
func (w *coreWorld) build() error {
	if w.core != nil || w.buildErr != nil {
		return w.buildErr
	}
	w.buildErr = func() error {
		// As the composition root: the grants of the dialogs are saved, the
		// user's defaults applied at once (ADR 0079).
		if w.grants == nil {
			if w.permissions == nil {
				w.ownGrants = &commandtest.Permissions{}
				w.permissions = w.ownGrants
			}
			perms, _ := w.permissions.(*commandtest.Permissions)
			if perms == nil {
				perms = &commandtest.Permissions{}
			}
			w.grants = &commandtest.Grants{Perms: perms, OnDefaults: func(g []ports.Grant) { _ = w.applyDefaults(g) }}
		}
		p, err := w.policy()
		if err != nil {
			return err
		}
		c, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver, Journal: w.journal, Incognito: w.incognito,
			Permissions: w.permissions, Grants: w.grants, IsIncognito: w.isIncognito, Timeout: testTimeout})
		if err != nil {
			return fmt.Errorf("core: %w", err)
		}
		w.core, w.registry = c, registry.New()
		for _, name := range w.order {
			var h command.Handler = w.handlers[name]
			if w.targeted[name] {
				h = commandtest.Targeted{Handler: w.handlers[name]}
			}
			cmd, err := c.Wrap(h)
			if err != nil {
				return fmt.Errorf("tool %s: %w", name, err)
			}
			if err := w.registry.Register(cmd); err != nil {
				return fmt.Errorf("registry: %w", err)
			}
		}
		if w.requests {
			cmd, err := c.Wrap(c.PermissionRequest(w.registry.Lookup))
			if err != nil {
				return fmt.Errorf("permissions.request: %w", err)
			}
			if err := w.registry.Register(cmd); err != nil {
				return fmt.Errorf("registry: %w", err)
			}
		}
		return nil
	}()
	return w.buildErr
}

// policy is the user's policy: their rules over the built-in defaults, with
// their contamination settings.
func (w *coreWorld) policy() (*policy.Policy, error) {
	p, err := policy.WithDefaults(w.rules, w.defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	if p, err = p.WithContamination(w.contamination); err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p.WithGrants(w.contaminatedGrants), nil
}

// applyDefaults saves the dedicated grants of the user's defaults and
// applies them, as a save of the settings does (corePolicy, SetPolicy).
func (w *coreWorld) applyDefaults(grants []ports.Grant) error {
	w.contaminatedGrants = ports.CloneGrants(grants)
	if w.core == nil {
		return nil
	}
	p, err := w.policy()
	if err != nil {
		return err
	}
	w.core.SetPolicy(p)
	return nil
}

func (w *coreWorld) handler(name string) (*commandtest.Handler, error) {
	h, ok := w.handlers[name]
	if !ok {
		return nil, fmt.Errorf("tool %q not declared in the scenario", name)
	}
	return h, nil
}

func (w *coreWorld) execute(ctx context.Context, name, args string) error {
	if err := w.build(); err != nil {
		return err
	}
	conv := w.conv
	if conv == "" {
		conv = "conversation"
	}
	inv := command.Invocation{
		Conversation: conv,
		Chain:        []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}},
		Contaminated: w.contaminated,
	}
	w.result, w.execErr = w.registry.Execute(ctx, inv, ports.ToolCall{ID: "call", Name: name, Args: json.RawMessage(args)})
	w.called = true
	return nil
}

// Vocabulary: the scenarios' words and the code's values.

var levels = map[string]ports.PermissionLevel{
	"auto":      ports.LevelAuto,
	"confirm":   ports.LevelConfirm,
	"forbidden": ports.LevelForbidden,
}

var statuses = map[string]command.Status{
	"succeeded":         command.StatusSuccess,
	"invalid arguments": command.StatusInvalidArgs,
	"forbidden":         command.StatusForbidden,
	"rejected":          command.StatusRejected,
	"failed":            command.StatusFailed,
	"timed out":         command.StatusTimeout,
	"cancelled":         command.StatusCancelled,
	"unknown tool":      command.StatusUnknownTool,
}

var decisions = map[string]ports.DecisionKind{
	"auto":      ports.DecisionAuto,
	"approved":  ports.DecisionApproved,
	"granted":   ports.DecisionGranted,
	"rejected":  ports.DecisionRejected,
	"forbidden": ports.DecisionForbidden,
	"none":      ports.DecisionNone,
}

var outcomes = map[string]ports.Outcome{
	"success":   ports.OutcomeSuccess,
	"error":     ports.OutcomeError,
	"cancelled": ports.OutcomeCancelled,
	"timed out": ports.OutcomeTimeout,
	"not run":   ports.OutcomeNotRun,
}

var scopes = map[string]ports.Scope{
	"once":         ports.ScopeOnce,
	"session":      ports.ScopeSession,
	"conversation": ports.ScopeConversation,
	"defaults":     ports.ScopeDefaults,
}

var reasons = map[string]ports.ApprovalReason{
	"the configuration": ports.ReasonPolicy,
	"the taint":         ports.ReasonContaminated,
	"the constraints":   ports.ReasonConstraint,
}

func lookup[V any](m map[string]V, kind, word string) (V, error) {
	v, ok := m[word]
	if !ok {
		var zero V
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, fmt.Sprintf("%q", k))
		}
		slices.Sort(keys)
		return zero, fmt.Errorf("unknown %s %q (expected: %s)", kind, word, strings.Join(keys, ", "))
	}
	return v, nil
}

func beforeCounting(n *int) godog.BeforeScenarioHook {
	return func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*n++
		return ctx, nil
	}
}

func initCore(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		world = newCoreWorld()
		return ctx, nil
	})

	// The user's configuration.
	step(sc, `^a rule "([^"]+)" at level "([^"]+)"$`, func(pattern, word string) error {
		level, err := lookup(levels, "level", word)
		if err != nil {
			return err
		}
		world.rules = append(world.rules, ports.PermissionRule{Pattern: pattern, Level: level})
		return nil
	})
	step(sc, `^the following rules:$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			level, err := lookup(levels, "level", row.Cells[1].Value)
			if err != nil {
				return err
			}
			world.rules = append(world.rules, ports.PermissionRule{Pattern: row.Cells[0].Value, Level: level})
		}
		return nil
	})
	step(sc, `^the conversation is already tainted$`, func() { world.contaminated = true })

	// Tools.
	step(sc, `^a (read-only|side-effect) tool "([^"]+)"(?: whose output is (trusted|untrusted))?$`,
		func(impact, name, trust string) error {
			if _, exists := world.handlers[name]; exists {
				return fmt.Errorf("tool %q declared twice", name)
			}
			h := commandtest.NewHandler(name)
			if impact == "side-effect" {
				h.Impact = command.SideEffect
			}
			if trust == "untrusted" {
				h.Trust = command.Untrusted
			}
			h.OnRun = func() { world.log.Add("run of " + name) }
			world.handlers[name] = h
			world.order = append(world.order, name)
			return nil
		})
	step(sc, `^the tool "([^"]+)" expects arguments matching the schema:$`, func(name string, schema *godog.DocString) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Schema = schema.Content
		return nil
	})
	step(sc, `^the tool "([^"]+)" responds "([^"]*)"$`, func(name, text string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Text = text
		return nil
	})
	step(sc, `^the tool "([^"]+)" fails with the error "([^"]*)"$`, func(name, msg string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{}, errors.New(msg)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" takes longer than the timeout$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
			<-ctx.Done()
			return command.Output{}, ctx.Err()
		}
		return nil
	})

	// The user's decisions.
	step(sc, `^the user approves(?: (once|for the session))?$`, func(scope string) {
		s := ports.ScopeOnce
		if scope == "for the session" {
			s = ports.ScopeSession
		}
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: s}, nil
		}
	})
	step(sc, `^the user approves, replacing the arguments with (\{.*\})$`, func(args string) {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(args)}, nil
		}
	})
	step(sc, `^the user refuses(?: with the note "([^"]*)")?$`, func(note string) {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected, Note: note}, nil
		}
	})
	step(sc, `^the user does not answer$`, func() {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{}, errors.New("validation window closed")
		}
	})

	// Actions.
	step(sc, `^the model calls the tool "([^"]+)"(?: with (.+))?$`, func(ctx context.Context, name, args string) error {
		return world.execute(ctx, name, args)
	})
	step(sc, `^the model calls the tool "([^"]+)" and the user cancels during the run$`, func(ctx context.Context, name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		h.Fn = func(runCtx context.Context, _ json.RawMessage) (command.Output, error) {
			cancel()
			<-runCtx.Done()
			return command.Output{}, runCtx.Err()
		}
		return world.execute(ctx, name, "")
	})

	// A call the user approved in Kleia's own window before it was made
	// (F1-9): made by an adapter on the user's gesture, never by the model.
	step(sc, `^Kleia runs the tool "([^"]+)" with (\{.*\}), approved beforehand by the user in its own window$`,
		func(ctx context.Context, name, arguments string) error {
			if err := world.build(); err != nil {
				return err
			}
			tool, ok := world.registry.Lookup(name)
			if !ok {
				return fmt.Errorf("tool %q not registered", name)
			}
			invocation := command.Invocation{
				Conversation: "conversation",
				Chain:        []ports.Caller{{Kind: ports.CallerUser, ID: "user"}},
				UserApproved: true,
			}
			world.result, world.execErr = tool.Execute(ctx, invocation, json.RawMessage(arguments))
			world.called = true
			return nil
		})

	// Checks.
	step(sc, `^the journal records the call to "([^"]+)" as made by the user$`, func(name string) error {
		entries := world.journal.Entries()
		if len(entries) != 1 {
			return fmt.Errorf("%d journal entry(ies), expected 1", len(entries))
		}
		want := []ports.Caller{{Kind: ports.CallerUser, ID: "user"}}
		if entry := entries[0]; entry.Tool != name || !slices.Equal(entry.Chain, want) {
			return fmt.Errorf("journal: tool %q by %+v, expected %q by %+v", entry.Tool, entry.Chain, name, want)
		}
		return nil
	})
	step(sc, `^the call ends with "([^"]+)"$`, func(word string) error {
		want, err := lookup(statuses, "status", word)
		if err != nil {
			return err
		}
		if !world.called {
			return errors.New("no tool call in the scenario")
		}
		if world.result.Status != want {
			return fmt.Errorf("status %q, expected %q (note: %q, error: %w)", world.result.Status, want, world.result.Note, world.execErr)
		}
		return nil
	})
	step(sc, `^the model receives a message containing "([^"]*)"$`, func(text string) error {
		if got := world.result.Text(); !strings.Contains(got, text) {
			return fmt.Errorf("message sent back to the model: %q, expected a message containing %q", got, text)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" is not run$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if n := len(h.Calls()); n != 0 {
			return fmt.Errorf("tool run %d times", n)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" is run with (\{.*\})$`, func(name, args string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		calls := h.Calls()
		if len(calls) != 1 {
			return fmt.Errorf("tool run %d times, expected 1", len(calls))
		}
		if !sameJSON(calls[0], json.RawMessage(args)) {
			return fmt.Errorf("arguments received %s, expected %s", calls[0], args)
		}
		return nil
	})
	step(sc, `^no validation is requested$`, func() error {
		if n := len(world.approver.Requests()); n != 0 {
			return fmt.Errorf("%d validation request(s)", n)
		}
		return nil
	})
	step(sc, `^a validation is requested because of (the configuration|the taint|the constraints)$`, func(word string) error {
		req, err := lastApproval()
		if err != nil {
			return err
		}
		want, err := lookup(reasons, "reason", word)
		if err != nil {
			return err
		}
		if req.Reason != want {
			return fmt.Errorf("reason %q, expected %q", req.Reason, want)
		}
		return nil
	})
	step(sc, `^the validation offers only the scope "([^"]+)"$`, func(word string) error {
		return expectScopes([]string{word})
	})
	step(sc, `^the validation offers the scopes ((?:"[^"]+"(?:, | and )?)+)$`, func(list string) error {
		return expectScopes(quotedWords(list))
	})
	step(sc, `^the result (is|is not) marked untrusted$`, func(is string) error {
		if want := is == "is"; world.result.Untrusted != want {
			return fmt.Errorf("untrusted = %v, expected %v", world.result.Untrusted, want)
		}
		return nil
	})
	step(sc, `^the steps run in order:$`, func(table *godog.Table) error {
		want := make([]string, 0, len(table.Rows))
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		got := translateSteps(world.log.Steps())
		if !slices.Equal(got, want) {
			return fmt.Errorf("steps %q, expected %q", got, want)
		}
		return nil
	})
	step(sc, `^the journal records the call with the decision "([^"]+)" and the outcome "([^"]+)"$`, func(d, o string) error {
		decision, err := lookup(decisions, "decision", d)
		if err != nil {
			return err
		}
		outcome, err := lookup(outcomes, "outcome", o)
		if err != nil {
			return err
		}
		entries := world.journal.Entries()
		if len(entries) != 1 {
			return fmt.Errorf("%d journal entry(ies), expected 1", len(entries))
		}
		if e := entries[0]; e.Decision != decision || e.Outcome != outcome {
			return fmt.Errorf("journal: decision %q and outcome %q, expected %q and %q", e.Decision, e.Outcome, decision, outcome)
		}
		return nil
	})
}

// quotedWords are the double-quoted words of a list ("a", "b" and "c").
func quotedWords(list string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(list, -1) {
		out = append(out, m[1])
	}
	return out
}

// asScopes are the scopes named by words.
func asScopes(words []string) []ports.Scope {
	out := make([]ports.Scope, 0, len(words))
	for _, w := range words {
		out = append(out, ports.Scope(w))
	}
	return out
}

func lastApproval() (ports.ApprovalRequest, error) {
	reqs := world.approver.Requests()
	if len(reqs) == 0 {
		return ports.ApprovalRequest{}, errors.New("no validation requested")
	}
	return reqs[len(reqs)-1], nil
}

func expectScopes(words []string) error {
	req, err := lastApproval()
	if err != nil {
		return err
	}
	want := make([]ports.Scope, 0, len(words))
	for _, w := range words {
		s, err := lookup(scopes, "scope", w)
		if err != nil {
			return err
		}
		want = append(want, s)
	}
	if !slices.Equal(req.Scopes, want) {
		return fmt.Errorf("scopes offered %q, expected %q", req.Scopes, want)
	}
	return nil
}

// translateSteps translates the steps recorded by the doubles into the
// scenarios' vocabulary.
func translateSteps(steps []string) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		switch s {
		case "approve":
			out = append(out, "validation")
		default:
			out = append(out, s)
		}
	}
	return out
}

func sameJSON(a, b json.RawMessage) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	ja, _ := json.Marshal(va)
	jb, _ := json.Marshal(vb)
	return string(ja) == string(jb)
}
