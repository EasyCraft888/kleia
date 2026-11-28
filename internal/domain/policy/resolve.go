package policy

import "github.com/easycraft/kleia/internal/ports"

// Call describes a tool call to resolve.
type Call struct {
	Tool         string
	SideEffect   bool // the tool changes something outside the conversation
	Contaminated bool // the conversation holds untrusted content
	// OnceOnly: the tool allows "once" approvals only (command.Spec.OnceOnly).
	OnceOnly bool
	// Targets are what the call touches (command.Targeter), checked against
	// the rules' constraints (ADR 0079); nil: not known, the rules' levels.
	Targets *ports.Targets
}

// Resolution is the effective level of a call.
type Resolution struct {
	Level   ports.PermissionLevel
	Pattern string               // rule applied, empty for the default level
	Reason  ports.ApprovalReason // cause of the confirmation, if Level is confirm
	Scopes  []ports.Scope        // scopes offered to the user, if Level is confirm
	// Contaminated: the call comes from a contaminated conversation, whatever
	// the reason of the confirmation (ADR 0048).
	Contaminated bool
}

// Resolve applies the configuration then the contamination rule: in a
// contaminated conversation, a tool with a side effect is "to confirm" even
// if the configuration says automatic. "For this session" is offered in a
// clean conversation only; a contaminated one offers instead "yes, always,
// even in contaminated conversations", for the conversation, its project
// (ADR 0082) or the user's defaults, unless the user restored the strict rule (ADR 0079). A forbidden
// tool stays so in every case. A once-only tool is offered the scope "once"
// only, in every conversation. A call outside the constraints of its rule
// gets their Outside level, with the reason ports.ReasonConstraint, also
// set on a refusal it causes (ADR 0079).
func (p *Policy) Resolve(c Call) Resolution {
	match := p.LevelOf(c.Tool, c.Targets)
	res := Resolution{Level: match.Level, Pattern: match.Pattern, Contaminated: c.Contaminated}
	switch match.Level {
	case ports.LevelForbidden:
		if match.Outside {
			res.Reason = ports.ReasonConstraint
		}
		return res
	case ports.LevelAuto:
		if !c.Contaminated || !c.SideEffect {
			return res
		}
		res.Level = ports.LevelConfirm
		res.Reason = ports.ReasonContaminated
	case ports.LevelConfirm:
		res.Reason = ports.ReasonPolicy
		if match.Outside {
			res.Reason = ports.ReasonConstraint
		}
	}
	switch {
	case c.OnceOnly || (c.Contaminated && !p.SessionWhenContaminated()):
		res.Scopes = []ports.Scope{ports.ScopeOnce}
	case c.Contaminated && p.InProject():
		// In a project conversation, the project too (ADR 0082).
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeProject, ports.ScopeDefaults}
	case c.Contaminated:
		// "Yes, always, even in contaminated conversations", saved in the
		// conversation or the user's defaults (ADR 0079).
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}
	default:
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	}
	return res
}
