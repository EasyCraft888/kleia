package ports

import (
	"context"
	"encoding/json"
)

// Approver est le port de validation, appelé avant toute action « à
// confirmer ». Sans réponse (erreur, contexte annulé), la demande vaut refus :
// jamais de validation automatique par expiration.
type Approver interface {
	Approve(ctx context.Context, req ApprovalRequest) (Decision, error)
}

// ApprovalID identifie une demande de validation.
type ApprovalID string

// ViewType désigne la vue dédiée à une demande (brouillon d'email,
// suppression de fichiers…). Vide : vue générique.
type ViewType string

// ApprovalReason est la cause d'une demande de validation.
type ApprovalReason string

// Causes possibles d'une demande de validation.
const (
	// ReasonPolicy : la configuration de l'utilisateur demande une confirmation.
	ReasonPolicy ApprovalReason = "policy"
	// ReasonContaminated : la session contient du contenu non fiable.
	ReasonContaminated ApprovalReason = "contaminated"
)

// ApprovalRequest est une demande de validation présentée à l'utilisateur.
type ApprovalRequest struct {
	ID           ApprovalID
	Tool         string
	Args         json.RawMessage
	View         ViewType
	Chain        []Caller
	Reason       ApprovalReason
	Scopes       []Scope // portées proposées ; « une fois » seulement si contaminée
	Conversation ConversationID
	// Schema is the tool's InputSchema: without a dedicated view, the user
	// edits the arguments in a form generated from it (ADR 0009).
	Schema json.RawMessage
	// Details are what the tool resolved for the user to see, beyond the
	// arguments (the sender address of an email). Shown, never journaled.
	Details map[string]string
}

// Verdict est la réponse de l'utilisateur.
type Verdict string

// Verdicts possibles.
const (
	VerdictApproved Verdict = "approved"
	VerdictRejected Verdict = "rejected"
)

// Scope est la portée d'une approbation. Il n'existe pas de portée « toujours » :
// un changement permanent se fait dans les réglages.
type Scope string

// Portées possibles d'une approbation.
const (
	ScopeOnce    Scope = "once"
	ScopeSession Scope = "session"
)

// Decision est la décision de l'utilisateur.
type Decision struct {
	Verdict    Verdict
	EditedArgs json.RawMessage // arguments modifiés, revalidés contre le schéma
	Note       string          // explication renvoyée au modèle en cas de refus
	Scope      Scope
}

// CallerKind est la nature d'un maillon de la chaîne d'appel.
type CallerKind string

// Natures possibles d'un appelant.
const (
	CallerAgent  CallerKind = "agent"
	CallerPlugin CallerKind = "plugin"
	CallerModule CallerKind = "module"
	// CallerUser: the user asked for the call directly (a skill invoked
	// from the composer, E18-8).
	CallerUser CallerKind = "user"
)

// Caller est un maillon de la chaîne d'appel (agent → plugin docker → …).
type Caller struct {
	Kind CallerKind
	ID   string
}
