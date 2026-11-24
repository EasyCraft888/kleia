package policy

import "github.com/easycraft/kleia/internal/ports"

// Call describes a tool call to resolve.
type Call struct {
	Tool         string
	SideEffect   bool // the tool changes something outside the conversation
	Contaminated bool // the conversation holds untrusted content
	// OnceOnly: the tool allows "once" approvals only (command.Spec.OnceOnly).
	OnceOnly bool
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
// if the configuration says automatic. "For this session" stays offered
// there, unless the user restored the strict rule (ADR 0048). A forbidden
// tool stays so in every case. A once-only tool is offered the scope "once"
// only, in every conversation.
func (p *Policy) Resolve(c Call) Resolution {
	match := p.Level(c.Tool)
	res := Resolution{Level: match.Level, Pattern: match.Pattern, Contaminated: c.Contaminated}
	switch match.Level {
	case ports.LevelForbidden:
		return res
	case ports.LevelAuto:
		if !c.Contaminated || !c.SideEffect {
			return res
		}
		res.Level = ports.LevelConfirm
		res.Reason = ports.ReasonContaminated
	case ports.LevelConfirm:
		res.Reason = ports.ReasonPolicy
	}
	if c.OnceOnly || (c.Contaminated && !p.SessionWhenContaminated()) {
		res.Scopes = []ports.Scope{ports.ScopeOnce}
	} else {
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	}
	return res
}
