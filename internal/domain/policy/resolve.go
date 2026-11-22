package policy

import "github.com/easycraft/kleia/internal/ports"

// Call décrit un appel d'outil à résoudre.
type Call struct {
	Tool         string
	SideEffect   bool // l'outil modifie quelque chose hors de la conversation
	Contaminated bool // la conversation contient du contenu non fiable
	// OnceOnly: the tool allows "once" approvals only (command.Spec.OnceOnly).
	OnceOnly bool
}

// Resolution est le niveau effectif d'un appel.
type Resolution struct {
	Level   ports.PermissionLevel
	Pattern string               // règle appliquée, vide pour le niveau par défaut
	Reason  ports.ApprovalReason // cause de la confirmation, si Level vaut confirm
	Scopes  []ports.Scope        // portées proposées à l'utilisateur, si Level vaut confirm
}

// Resolve applique la configuration puis la règle de contamination : dans une
// conversation contaminée, un outil à effet de bord est « à confirmer » même
// si la configuration le dit automatique, et seule la portée « une fois » est
// proposée. Un outil interdit le reste dans tous les cas. A once-only tool is
// offered the scope "once" only, in every conversation.
func (p *Policy) Resolve(c Call) Resolution {
	match := p.Level(c.Tool)
	res := Resolution{Level: match.Level, Pattern: match.Pattern}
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
	if c.Contaminated || c.OnceOnly {
		res.Scopes = []ports.Scope{ports.ScopeOnce}
	} else {
		res.Scopes = []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	}
	return res
}
