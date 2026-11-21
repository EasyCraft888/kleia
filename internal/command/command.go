package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrInvalidCommand est renvoyée par une Command qui n'a pas été construite par
// Core.Wrap (valeur zéro).
var ErrInvalidCommand = errors.New("command : commande non construite par le cœur")

// toolName : au moins un préfixe (module ou plugin) et un nom, en minuscules.
var toolName = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// Core construit les Command. C'est le seul constructeur de Command.
type Core struct{}

// NewCore crée le constructeur de Command.
func NewCore() *Core {
	return &Core{}
}

// Command enveloppe un Handler. Ses champs ne sont pas exportés : elle ne
// s'obtient que par Core.Wrap.
type Command struct {
	core    *Core
	handler Handler
	spec    Spec
	effects Effects
	schema  *jsonschema.Schema
}

// Wrap vérifie la déclaration d'un handler et l'enveloppe dans une Command.
// La spécification et les effets sont lus une seule fois, ici.
func (c *Core) Wrap(h Handler) (*Command, error) {
	if c == nil || h == nil {
		return nil, errors.New("command : cœur ou handler absent")
	}
	spec := h.Spec()
	if !toolName.MatchString(spec.Name) {
		return nil, fmt.Errorf("command : nom d'outil invalide %q (attendu prefixe.nom)", spec.Name)
	}
	effects := h.Effects()
	if !effects.valid() {
		return nil, fmt.Errorf("command : %s : effets non déclarés", spec.Name)
	}
	schema, err := compileSchema(spec.Name, spec.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("command : %s : %w", spec.Name, err)
	}
	return &Command{core: c, handler: h, spec: spec, effects: effects, schema: schema}, nil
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

// Invocation est le contexte d'un appel d'outil.
type Invocation struct {
	Conversation ports.ConversationID
	Chain        []ports.Caller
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
// partir des effets déclarés, jamais par le handler.
type Result struct {
	Status    Status
	Output    Output
	Untrusted bool
	Note      string // raison d'un refus ou d'un échec, renvoyée au modèle
}

// Execute exécute l'outil.
func (c *Command) Execute(ctx context.Context, _ Invocation, args json.RawMessage) (Result, error) {
	// 1. Intégrité.
	if !c.Valid() {
		return Result{Status: StatusFailed, Note: ErrInvalidCommand.Error()}, ErrInvalidCommand
	}
	// 2. Validation des arguments, avant toute autre étape.
	args = normalizeArgs(args)
	if err := c.validate(args); err != nil {
		return issue(StatusInvalidArgs, err)
	}
	out, err := c.handler.Run(ctx, args)
	if err != nil {
		return issue(StatusFailed, err)
	}
	return Result{Status: StatusSuccess, Output: out, Untrusted: c.effects.Output == Untrusted}, nil
}

// validate vérifie des arguments contre le schéma de l'outil. Elle sert aussi
// à revalider les arguments modifiés par l'utilisateur.
func (c *Command) validate(args json.RawMessage) error {
	return validateArgs(c.schema, args)
}

// issue transforme une erreur de l'appel en résultat renvoyé au modèle : ce
// n'est pas une erreur d'exécution de la Command.
func issue(status Status, err error) (Result, error) {
	return Result{Status: status, Note: err.Error()}, nil
}
