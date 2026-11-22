package command

import (
	"encoding/json"
	"errors"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrInvalidCommand est renvoyée par une Command qui n'a pas été construite par
// Core.Wrap (valeur zéro).
var ErrInvalidCommand = errors.New("command : commande non construite par le cœur")

// Command enveloppe un Handler. Ses champs ne sont pas exportés : elle ne
// s'obtient que par Core.Wrap.
type Command struct {
	core    *Core
	handler Handler
	spec    Spec
	effects Effects
	schema  *jsonschema.Schema
}

// Valid indique si la Command a été construite par le cœur.
func (c *Command) Valid() bool {
	return c != nil && c.core != nil && c.handler != nil && c.schema != nil
}

// Name renvoie le nom de l'outil.
func (c *Command) Name() string {
	if !c.Valid() {
		return ""
	}
	return c.spec.Name
}

// Spec renvoie la spécification de l'outil.
func (c *Command) Spec() Spec {
	if !c.Valid() {
		return Spec{}
	}
	return c.spec
}

// Effects renvoie les effets déclarés de l'outil.
func (c *Command) Effects() Effects {
	if !c.Valid() {
		return Effects{}
	}
	return c.effects
}

// Forbidden indique si l'outil est interdit par la configuration en vigueur.
// Une Command invalide est considérée comme interdite.
func (c *Command) Forbidden() bool {
	if !c.Valid() {
		return true
	}
	return c.core.Policy().Forbidden(c.spec.Name)
}

// validate vérifie des arguments contre le schéma de l'outil. Elle sert aussi
// à revalider les arguments modifiés par l'utilisateur.
func (c *Command) validate(args json.RawMessage) error {
	return validateArgs(c.schema, args)
}

// Invocation est le contexte d'un appel d'outil.
type Invocation struct {
	Conversation ports.ConversationID
	Chain        []ports.Caller // de l'agent jusqu'à l'appelant direct
	Contaminated bool
}

// Status est l'issue d'un appel, telle que présentée au modèle.
type Status string

// Issues possibles.
const (
	StatusSuccess     Status = "success"
	StatusInvalidArgs Status = "invalid_args"
	StatusForbidden   Status = "forbidden"
	StatusRejected    Status = "rejected"
	StatusFailed      Status = "failed"
	StatusTimeout     Status = "timeout"
	StatusCancelled   Status = "cancelled"
	StatusUnknownTool Status = "unknown_tool"
)

// Result est le résultat d'un appel. Untrusted est fixé par la Command, à
// partir des effets déclarés ; le handler peut seulement le relever par
// Output.External, jamais l'abaisser (ADR 0012).
type Result struct {
	Status    Status
	Decision  ports.DecisionKind
	Output    Output
	Untrusted bool
	Note      string // raison d'un refus ou d'un échec, renvoyée au modèle
}

// Text renvoie le contenu à transmettre au modèle.
func (r Result) Text() string {
	if r.Status == StatusSuccess {
		return r.Output.Text
	}
	if r.Note == "" {
		return string(r.Status)
	}
	return string(r.Status) + " : " + r.Note
}
