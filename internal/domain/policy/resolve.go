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
	// UserApproved: the user approved this very call in Kleia's own window
	// before it was made (command.Invocation.UserApproved): a call the
	// rules would confirm, from whatever rule, inside or outside its
	// constraints, runs instead of asking a second question; a forbidden
	// one is still refused.
	UserApproved bool
	// Foreign: the tool is not one of Kleia's own (an MCP server's). The
	// built-in default rules never give it their level by its name
	// (ADR 0099, audit K-13); the user's rules do.
	Foreign bool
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
	// UserApproved: the rules would confirm the call and the user's approval
	// beforehand answered it (Call.UserApproved): Level is auto, and the
	// call is journaled as approved (ADR 0092).
	UserApproved bool
}

// Resolve applies the configuration then the contamination rule: in a
// contaminated conversation, a tool with a side effect is "to confirm" even
// if the configuration says automatic. "For this session" is offered in a
// clean conversation only; a contaminated one offers instead "yes, always,
// even in contaminated conversations", for the conversation or the user's
// defaults, unless the user restored the strict rule (ADR 0079). A forbidden
// tool stays so in every case. A once-only tool is offered the scope "once"
// only, in every conversation. A call outside the constraints of its rule
// gets their Outside level, with the reason ports.ReasonConstraint, also
// set on a refusal it causes (ADR 0079); a call the user already approved
// outside the thread is automatic where it would be confirmed
// (Call.UserApproved).
func (p *Policy) Resolve(c Call) Resolution {
	match := p.levelOf(c.Tool, c.Targets, c.Foreign)
	approved := false
	if c.UserApproved && match.Level == ports.LevelConfirm {
		// The question is already answered: the viewer asked the user about
		// this very request (ADR 0088), and that answer is the
		// confirmation, whichever rule confirms it (the tool's, a
		// catch-all), inside or outside its constraints. A forbidden call
		// still refuses.
		match = Match{Level: ports.LevelAuto, Pattern: match.Pattern}
		approved = true
	}
	res := Resolution{Level: match.Level, Pattern: match.Pattern, Contaminated: c.Contaminated}
	switch match.Level {
	case ports.LevelForbidden:
		if match.Outside {
			res.Reason = ports.ReasonConstraint
		}
		return res
	case ports.LevelAuto:
		if !c.Contaminated || !c.SideEffect {
			res.UserApproved = approved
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
	case c.Contaminated:
		// "Yes, always, even in contaminated conversations", saved in the
		// conversation or the user's defaults (ADR 0079).
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}
	default:
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	}
	return res
}
