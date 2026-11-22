package command

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Handler est la logique métier d'un outil, écrite par un module ou relayée
// vers un plugin. Il ne déclare aucun niveau de validation : seul
// l'utilisateur le fixe.
type Handler interface {
	Spec() Spec
	Effects() Effects
	Run(ctx context.Context, args json.RawMessage) (Output, error)
}

// Spec décrit un outil.
type Spec struct {
	Name        string          // préfixé par le module ou le plugin : files.delete
	Description string          // description présentée au modèle
	InputSchema json.RawMessage // schéma JSON des arguments
	View        ports.ViewType  // vue dédiée dans la fenêtre de validation
	// Timeout overrides the core's maximum duration of a call (zero: the
	// core's). A tool that waits for the user (ask_user) needs more.
	Timeout time.Duration
}

// ToolSpec renvoie la description de l'outil telle que présentée au modèle.
func (s Spec) ToolSpec() ports.ToolSpec {
	return ports.ToolSpec{Name: s.Name, Description: s.Description, InputSchema: s.InputSchema}
}

// Impact indique si un outil modifie quelque chose hors de la conversation.
// La valeur zéro est invalide : un outil doit déclarer explicitement son impact.
// A request that leaves the machine (a web search) is a SideEffect.
type Impact int

// Impacts possibles.
const (
	_ Impact = iota
	ReadOnly
	SideEffect
)

// Trust indique si la sortie d'un outil est fiable. La valeur zéro est
// invalide : un outil doit déclarer explicitement la fiabilité de sa sortie.
type Trust int

// Niveaux de fiabilité possibles.
const (
	_ Trust = iota
	Trusted
	Untrusted
)

// Effects est la déclaration des effets d'un outil, figée à la construction de
// la Command.
type Effects struct {
	Impact Impact
	Output Trust
}

func (e Effects) valid() bool {
	return (e.Impact == ReadOnly || e.Impact == SideEffect) && (e.Output == Trusted || e.Output == Untrusted)
}

// Output est la sortie d'un handler. C'est la Command qui marque le résultat
// non fiable, à partir des effets déclarés.
type Output struct {
	Text string          // contenu renvoyé au modèle
	Data json.RawMessage // données structurées pour la vue, facultatives
	// External lets a handler raise the untrusted mark for this one result,
	// when only the content tells (a downloaded file read by a tool
	// declared Trusted). It can only raise the mark, never lower it: an
	// Untrusted declaration always marks the result (ADR 0012).
	External bool
}

// ErrInvalidArgs lets a handler refuse arguments the schema cannot describe
// (wrap it): the call ends with StatusInvalidArgs.
var ErrInvalidArgs = errors.New("arguments invalides")

type invocationKey struct{}

// InvocationFrom returns the invocation of the running call: conversation,
// call chain, taint. A handler reads it from its context.
func InvocationFrom(ctx context.Context) (Invocation, bool) {
	inv, ok := ctx.Value(invocationKey{}).(Invocation)
	return inv, ok
}
