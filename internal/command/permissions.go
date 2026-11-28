package command

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// PermissionRequestName is the name of the core tool the model asks for a
// permission with (ADR 0079).
const PermissionRequestName = "permissions.request"

// PermissionRequestTimeout is how long a permission request may wait for
// the user's answer.
const PermissionRequestTimeout = 12 * time.Hour

// Lookup finds a registered tool by its exact name: what the registry
// holds now (registry.Registry.Lookup).
type Lookup func(name string) (*Command, bool)

// RequestStatus is the outcome of a permission request, as the model reads
// it (ADR 0079).
type RequestStatus string

// Possible outcomes of a permission request.
const (
	RequestGranted        RequestStatus = "granted"
	RequestRefused        RequestStatus = "refused"
	RequestAlreadyAllowed RequestStatus = "already_allowed"
	RequestForbidden      RequestStatus = "forbidden"
	RequestUnknownTool    RequestStatus = "unknown_tool"
	RequestOnceOnly       RequestStatus = "once_only"
)

// RequestAnswer is the structured result of a permission request
// (Output.Data, ADR 0011).
type RequestAnswer struct {
	Status RequestStatus `json:"status"`
	// Scope is where a granted permission holds: once, conversation,
	// project (a conversation of a project, ADR 0082), or, in a
	// contaminated conversation, defaults (ADR 0079).
	Scope ports.Scope `json:"scope,omitempty"`
	// Note explains the outcome; for a refusal, the user's note if any.
	Note string `json:"note,omitempty"`
}

const permissionRequestSchema = `{
  "type": "object",
  "required": ["tool", "level", "reason"],
  "properties": {
    "tool": {"type": "string", "maxLength": 128, "pattern": "^[a-z0-9_]+(\\.[a-z0-9_]+)+$", "description": "The exact name of the tool the permission is for (files.write), never a pattern."},
    "level": {"type": "string", "enum": ["auto", "confirm"], "description": "auto: the tool runs without asking; confirm: it runs after the user approves each call."},
    "constraints": {
      "type": "object",
      "description": "Optional bounds of the permission: it covers only the calls inside them.",
      "properties": {
        "folders": {"type": "array", "items": {"type": "string", "minLength": 1}, "minItems": 1, "description": "Absolute folders, for the files tools."},
        "accounts": {"type": "array", "items": {"type": "string", "minLength": 1}, "minItems": 1, "description": "Email account ids, for the email tools."},
        "recipients": {"type": "array", "items": {"type": "string", "minLength": 1}, "minItems": 1, "description": "Addresses, or @domain for every address of a domain, for email.send."}
      },
      "additionalProperties": false
    },
    "reason": {"type": "string", "minLength": 1, "maxLength": 1000, "description": "Why the task needs it, in a sentence for the user."}
  },
  "additionalProperties": false
}`

type permissionArgs struct {
	Tool        string                `json:"tool"`
	Level       ports.PermissionLevel `json:"level"`
	Constraints *struct {
		Folders    []string `json:"folders"`
		Accounts   []string `json:"accounts"`
		Recipients []string `json:"recipients"`
	} `json:"constraints"`
	Reason string `json:"reason"`
}

// constraints are the asked constraints, nil when none is given, in the
// form they are saved in (policy.NormalizeConstraints: folders cleaned,
// "~" expanded, Outside confirm). A kind the target does not declare
// (Targeter.TargetKinds) could never bound it, and an invalid entry could
// not be saved: both are invalid arguments.
func (a permissionArgs) constraints(target *Command) (*ports.Constraints, error) {
	c := a.Constraints
	if c == nil || len(c.Folders)+len(c.Accounts)+len(c.Recipients) == 0 {
		return nil, nil
	}
	var declared []TargetKind
	if target.targets != nil {
		declared = target.targets.TargetKinds()
	}
	for kind, entries := range map[TargetKind][]string{TargetFolders: c.Folders, TargetAccounts: c.Accounts, TargetRecipients: c.Recipients} {
		if len(entries) > 0 && !slices.Contains(declared, kind) {
			return nil, fmt.Errorf("permissions.request: %s cannot be bounded by %s: %w", a.Tool, kind, ErrInvalidArgs)
		}
	}
	home, _ := os.UserHomeDir()
	rules := policy.NormalizeConstraints([]ports.PermissionRule{{
		Pattern: a.Tool, Level: a.Level,
		Constraints: &ports.Constraints{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients},
	}}, home)
	if _, err := policy.New(rules); err != nil {
		return nil, fmt.Errorf("permissions.request: %w: %w", err, ErrInvalidArgs)
	}
	return rules[0].Constraints, nil
}

// targetsOf are the asked constraints as the targets of a call: the
// level a rule gives the calls inside them. Nil without constraints.
func targetsOf(c *ports.Constraints) *ports.Targets {
	if c == nil {
		return nil
	}
	t := &ports.Targets{}
	if len(c.Folders) > 0 {
		t.Folders = c.Folders
	}
	if len(c.Accounts) > 0 {
		t.Accounts = c.Accounts
	}
	if len(c.Recipients) > 0 {
		t.Recipients = c.Recipients
	}
	return t
}

// PermissionRequest returns the core tool permissions.request (ADR 0079):
// the model asks the user for a permission, which only the user grants.
// It changes nothing by itself; the dialog is always shown, except for the
// requests answered without one (an unknown tool, a tool the user forbids,
// a once-only tool asked at auto, a level the tool already has). lookup
// finds the tool asked for among the registered ones.
func (c *Core) PermissionRequest(lookup Lookup) Handler {
	return &permissionRequest{core: c, lookup: lookup}
}

type permissionRequest struct {
	core   *Core
	lookup Lookup
}

func (h *permissionRequest) Spec() Spec {
	return Spec{
		Name: PermissionRequestName,
		Description: "Ask the user for a permission a task needs: a tool to run without asking (level auto), or to be allowed " +
			"again with an approval at each call (level confirm), optionally bounded to folders, accounts or recipients. " +
			"Ask only when a call was refused or keeps asking, with the reason in one sentence. The user decides; you never " +
			"change a permission yourself. The answer is {\"status\": \"granted\"|\"refused\"|\"already_allowed\"|" +
			"\"forbidden\"|\"unknown_tool\"|\"once_only\", \"scope\": \"once\"|\"conversation\"|\"project\"|\"defaults\", \"note\": ...}: " +
			"once covers only the next call of the tool.",
		InputSchema: json.RawMessage(permissionRequestSchema),
		Timeout:     PermissionRequestTimeout,
	}
}

// Effects: asking changes nothing; the user does.
func (h *permissionRequest) Effects() Effects {
	return Effects{Impact: ReadOnly, Output: Trusted}
}

func (h *permissionRequest) Run(ctx context.Context, raw json.RawMessage) (Output, error) {
	var args permissionArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return Output{}, fmt.Errorf("permissions.request: %w: %w", err, ErrInvalidArgs)
	}
	a, err := h.ask(ctx, args, raw)
	if err != nil {
		return Output{}, err
	}
	out, err := answer(a)
	if err != nil {
		return Output{}, err
	}
	// The journal keeps the request and its answer, never the reason the
	// model gave (ADR 0025, ADR 0079).
	// The name of an unknown tool is the model's text, not a tool: it is
	// not kept.
	out.Journal = map[string]string{"level": string(args.Level), "status": string(a.Status)}
	if a.Status != RequestUnknownTool {
		out.Journal["tool"] = args.Tool
	}
	if a.Scope != "" {
		out.Journal["scope"] = string(a.Scope)
	}
	return out, nil
}

// ask answers the request; the grant it saves is told to the journal.
func (h *permissionRequest) ask(ctx context.Context, args permissionArgs, raw json.RawMessage) (RequestAnswer, error) {
	inv, _ := InvocationFrom(ctx)
	c := h.core
	target, ok := h.find(args.Tool)
	if !ok {
		return RequestAnswer{Status: RequestUnknownTool, Note: "no tool is named " + args.Tool}, nil
	}
	constraints, err := args.constraints(target)
	if err != nil {
		return RequestAnswer{}, err
	}
	// The calls the request is about: inside its constraints, or any call.
	targets := targetsOf(constraints)
	ceilingPolicy := c.Policy()
	ceiling := ceilingPolicy.LevelOf(args.Tool, targets).Level
	if ceiling == ports.LevelForbidden {
		return forbiddenAnswer(args.Tool), nil
	}
	if target.spec.OnceOnly && args.Level == ports.LevelAuto {
		return RequestAnswer{Status: RequestOnceOnly, Note: args.Tool + " asks the user at each call: it cannot run without asking"}, nil
	}
	if inv.Conversation == "" {
		return RequestAnswer{Status: RequestRefused, Note: "a permission can only be granted in a conversation"}, nil
	}
	// The conversation's ceiling: the user's rules and its project's (ADR
	// 0082). A tool the project forbids stays forbidden, without a dialog.
	projectCeiling, err := c.ceilingFor(ctx, inv.Conversation)
	if err != nil {
		return RequestAnswer{}, err
	}
	if projectCeiling.LevelOf(args.Tool, targets).Level == ports.LevelForbidden {
		return forbiddenAnswer(args.Tool), nil
	}
	p, err := c.policyFor(ctx, inv.Conversation)
	if err != nil {
		return RequestAnswer{}, errcode.Wrap(errcode.CommandConversationSettingsUnavailable, err)
	}
	now := p.Resolve(policy.Call{
		Tool: args.Tool, SideEffect: target.effects.Impact == SideEffect, Contaminated: inv.Contaminated,
		OnceOnly: target.spec.OnceOnly, Targets: targets,
	})
	// A rule bounded by constraints gives its level inside them only: an
	// unbounded request is never already allowed by it.
	bounded := targets == nil && p.Constrained(args.Tool)
	if now.Level != ports.LevelForbidden && !policy.Stricter(now.Level, args.Level) && !bounded {
		return RequestAnswer{Status: RequestAlreadyAllowed, Note: fmt.Sprintf("%s is already at level %s in this conversation", args.Tool, now.Level)}, nil
	}
	if _, _, ok := c.dedicated(ctx, inv.Conversation, args.Tool, targets, p); ok && now.Level == ports.LevelConfirm && !target.spec.OnceOnly {
		return RequestAnswer{Status: RequestAlreadyAllowed, Note: args.Tool + " already runs without asking in this conversation"}, nil
	}

	// Above the ceiling, the conversation cannot hold it (ADR 0069 would
	// clamp it): once only, or, in a contaminated conversation, a dedicated
	// grant of the user's defaults. A tool the conversation forbids stays
	// refused whatever a one-shot grant says: only a rule of the
	// conversation helps. In a project conversation the ceiling is the
	// user's and the project's: above the project's only, "this project"
	// is offered too, which raises it (ADR 0082).
	aboveUser := policy.Stricter(ceiling, args.Level) || (targets == nil && ceilingPolicy.Constrained(args.Tool))
	above := aboveUser || policy.Stricter(projectCeiling.LevelOf(args.Tool, targets).Level, args.Level) ||
		(targets == nil && projectCeiling.Constrained(args.Tool))
	// "Yes, always, even in contaminated conversations" means never asking:
	// for a request at auto only. A request at confirm keeps its usual
	// choices, the rule asking at each call anyway (ADR 0079).
	dedicated := inv.Contaminated && args.Level == ports.LevelAuto
	reach := ceilingReach{above: above, project: projectCeiling.InProject() && !aboveUser}
	scopes := c.requestScopes(inv, p, now.Level, reach, target.spec.OnceOnly, dedicated)
	if len(scopes) == 0 {
		return forbiddenAnswer(args.Tool), nil
	}
	decision, err := c.approver.Approve(ctx, ports.ApprovalRequest{
		ID:           newApprovalID(),
		Tool:         PermissionRequestName,
		Args:         raw,
		View:         ports.ViewPermission,
		Chain:        inv.Chain,
		Reason:       ports.ReasonPolicy,
		Scopes:       scopes,
		Contaminated: inv.Contaminated,
		Conversation: inv.Conversation,
		CallID:       inv.CallID,
		Permission: &ports.PermissionAsk{
			Tool: args.Tool, Level: args.Level, Constraints: constraints, Reason: args.Reason, AboveCeiling: above,
		},
	})
	if ctx.Err() != nil {
		return RequestAnswer{}, fmt.Errorf("permissions.request: %w", ctx.Err())
	}
	if err != nil {
		return RequestAnswer{Status: RequestRefused, Note: "the request got no answer"}, nil //nolint:nilerr // without an answer, the request is refused
	}
	if decision.Verdict != ports.VerdictApproved {
		return RequestAnswer{Status: RequestRefused, Note: decision.Note}, nil
	}
	// A scope that was not offered is never upgraded to: "once" if it was
	// offered, a refusal otherwise.
	scope := decision.Scope
	// In a contaminated conversation, a scope other than once is "yes,
	// always, even in contaminated conversations" only.
	if dedicated && scope != ports.ScopeOnce && !decision.EvenContaminated {
		scope = ports.ScopeOnce
	}
	if !slices.Contains(scopes, scope) {
		if !slices.Contains(scopes, ports.ScopeOnce) {
			return RequestAnswer{Status: RequestRefused, Note: "the answer named a scope that was not offered"}, nil
		}
		scope = ports.ScopeOnce
	}
	rule := ports.PermissionRule{Pattern: args.Tool, Level: args.Level, Constraints: constraints}
	// Each grant is told to the journal as soon as it is saved (noteGrant):
	// a live grant is journaled even when the call then fails.
	record := func(scope ports.Scope, even bool) *ports.GrantRecord {
		return &ports.GrantRecord{Tool: args.Tool, Level: args.Level, Scope: scope, EvenContaminated: even, Constraints: constraints.Clone()}
	}
	switch {
	case scope == ports.ScopeProject:
		return c.grantProject(ctx, inv, rule, constraints, dedicated, record)
	case dedicated && scope != ports.ScopeOnce:
		// "Yes, always, even in contaminated conversations": the rule in
		// the conversation, as "this conversation" does, then the dedicated
		// grant where the user chose (ADR 0079). The rule first: a
		// dedicated grant is never left live without it.
		if inv.Conversation != "" && !above {
			if err := c.saved.GrantRule(ctx, inv.Conversation, rule); err != nil {
				return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
			}
			noteGrant(ctx, record(ports.ScopeConversation, false))
		}
		grant := ports.Grant{Tool: args.Tool, Constraints: constraints}
		if err := c.saved.GrantContaminated(ctx, inv.Conversation, grant, scope); err != nil {
			return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
		}
		noteGrant(ctx, record(scope, true))
		return RequestAnswer{Status: RequestGranted, Scope: scope,
			Note: fmt.Sprintf("%s runs without asking, even in contaminated conversations", args.Tool)}, nil
	case scope == ports.ScopeConversation:
		if err := c.saved.GrantRule(ctx, inv.Conversation, rule); err != nil {
			return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
		}
		noteGrant(ctx, record(scope, false))
		return RequestAnswer{Status: RequestGranted, Scope: scope,
			Note: fmt.Sprintf("%s is at level %s for the rest of this conversation", args.Tool, args.Level)}, nil
	}
	c.grants.addOnce(grantKey{conversation: inv.Conversation, tool: args.Tool, contaminated: inv.Contaminated}, args.Level, constraints)
	noteGrant(ctx, record(ports.ScopeOnce, false))
	return RequestAnswer{Status: RequestGranted, Scope: ports.ScopeOnce,
		Note: fmt.Sprintf("the next call of %s in this conversation runs at level %s", args.Tool, args.Level)}, nil
}

// ceilingReach is where a permission request stands against the ceiling
// of its conversation (ADR 0082).
type ceilingReach struct {
	// above: looser than the user's rules or the project's give the tool,
	// so the conversation cannot hold the rule.
	above bool
	// project: the conversation belongs to a project and the request is
	// within the user's rules, so the project can hold it.
	project bool
}

// requestScopes are the scopes a permission request may be granted for
// (ADR 0079, ADR 0082). Once, unless the conversation forbids the tool.
// Without a dedicated grant (a clean conversation, or a request at
// confirm), the conversation, when the rule can be saved there: not above
// the ceiling; the project, when it can hold the rule. With one (a request
// at auto in a contaminated conversation), "yes, always, even in
// contaminated conversations", unless the strict rule hides it or the tool
// is once-only: in the conversation when its rule can be saved there, in
// the project when it can hold the rule, in the user's defaults unless the
// request is above the project's ceiling, the conversation forbids the tool
// and its rule cannot be saved, or the conversation is incognito.
func (c *Core) requestScopes(inv Invocation, p *policy.Policy, now ports.PermissionLevel, reach ceilingReach, onceOnly, dedicated bool) []ports.Scope {
	var scopes []ports.Scope
	if now != ports.LevelForbidden {
		scopes = append(scopes, ports.ScopeOnce)
	}
	if c.saved == nil {
		return scopes
	}
	ruleSaved := inv.Conversation != "" && !reach.above
	if dedicated && (onceOnly || !p.SessionWhenContaminated()) {
		return scopes
	}
	if ruleSaved {
		scopes = append(scopes, ports.ScopeConversation)
	}
	if reach.project {
		scopes = append(scopes, ports.ScopeProject)
	}
	// Above the project's ceiling, the project is the only saved scope: a
	// dedicated grant of the defaults would not lift its stricter rule.
	if dedicated && (!reach.above || !reach.project) && (ruleSaved || reach.project || now != ports.LevelForbidden) && c.defaultsOffered(inv.Conversation) {
		scopes = append(scopes, ports.ScopeDefaults)
	}
	return scopes
}

// grantProject saves a permission granted "for this project" (ADR 0082):
// the rule in the project's rules, which raises the ceiling of all its
// conversations, then in the conversation's own, so the conversation that
// asked gets it whatever its own rules held; and, for "yes, always, even in
// contaminated conversations", the project's dedicated grant. Each grant
// of the project is told to the journal as soon as it is saved.
func (c *Core) grantProject(ctx context.Context, inv Invocation, rule ports.PermissionRule, constraints *ports.Constraints,
	dedicated bool, record func(ports.Scope, bool) *ports.GrantRecord,
) (RequestAnswer, error) {
	if err := c.saved.GrantProjectRule(ctx, inv.Conversation, rule); err != nil {
		return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
	}
	// The project's rule is live for all its conversations: journaled now,
	// even if the conversation's own save then fails.
	noteGrant(ctx, record(ports.ScopeProject, false))
	if err := c.saved.GrantRule(ctx, inv.Conversation, rule); err != nil {
		return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
	}
	if !dedicated {
		return RequestAnswer{Status: RequestGranted, Scope: ports.ScopeProject,
			Note: fmt.Sprintf("%s is at level %s in every conversation of this project", rule.Pattern, rule.Level)}, nil
	}
	grant := ports.Grant{Tool: rule.Pattern, Constraints: constraints}
	if err := c.saved.GrantContaminated(ctx, inv.Conversation, grant, ports.ScopeProject); err != nil {
		return RequestAnswer{}, errcode.Wrap(errcode.CommandGrantUnsaved, err)
	}
	noteGrant(ctx, record(ports.ScopeProject, true))
	return RequestAnswer{Status: RequestGranted, Scope: ports.ScopeProject,
		Note: fmt.Sprintf("%s runs without asking in this project, even in contaminated conversations", rule.Pattern)}, nil
}

// find is the registered tool named name, exactly.
func (h *permissionRequest) find(name string) (*Command, bool) {
	if h.lookup == nil {
		return nil, false
	}
	cmd, ok := h.lookup(name)
	if !ok || !cmd.Valid() {
		return nil, false
	}
	return cmd, true
}

// forbiddenAnswer is the answer to a request for a tool the user
// forbids: it stays forbidden (ADR 0069).
func forbiddenAnswer(tool string) RequestAnswer {
	return RequestAnswer{Status: RequestForbidden, Note: "the user's settings forbid " + tool + ": it cannot be requested"}
}

// answer is the output of a permission request: the structured answer, and
// the same in a sentence the model reads.
func answer(a RequestAnswer) (Output, error) {
	data, err := json.Marshal(a)
	if err != nil {
		return Output{}, fmt.Errorf("permissions.request: %w", err)
	}
	text := []string{string(a.Status)}
	if a.Scope != "" {
		text[0] += " (" + string(a.Scope) + ")"
	}
	if a.Note != "" {
		text = append(text, a.Note)
	}
	return Output{Text: strings.Join(text, ": ") + "\n" + string(data), Data: data}, nil
}
