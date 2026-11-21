// Package commandtest fournit des doublures pour tester les Command : handler
// espion, Approver scénarisé et journal en mémoire.
package commandtest

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/easycraft/kleia/internal/command"
)

// Handler est un handler espion. Fn, si renseignée, remplace l'exécution par
// défaut (qui renvoie Text).
type Handler struct {
	Name   string
	Schema string
	Impact command.Impact
	Trust  command.Trust
	Text   string
	Fn     func(ctx context.Context, args json.RawMessage) (command.Output, error)
	OnRun  func() // appelée au début de Run, pour vérifier l'ordre des étapes
	mu     sync.Mutex
	calls  []json.RawMessage
}

// NewHandler crée un handler en lecture seule, à sortie fiable, sans schéma
// contraignant.
func NewHandler(name string) *Handler {
	return &Handler{Name: name, Impact: command.ReadOnly, Trust: command.Trusted, Text: "ok"}
}

// Spec implémente command.Handler.
func (h *Handler) Spec() command.Spec {
	schema := h.Schema
	if schema == "" {
		schema = `{"type":"object"}`
	}
	return command.Spec{Name: h.Name, Description: "outil de test " + h.Name, InputSchema: json.RawMessage(schema)}
}

// Effects implémente command.Handler.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: h.Impact, Output: h.Trust}
}

// Run implémente command.Handler.
func (h *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	h.mu.Lock()
	h.calls = append(h.calls, args)
	h.mu.Unlock()
	if h.OnRun != nil {
		h.OnRun()
	}
	if h.Fn != nil {
		return h.Fn(ctx, args)
	}
	return command.Output{Text: h.Text}, nil
}

// Calls renvoie les arguments reçus par chaque appel de Run.
func (h *Handler) Calls() []json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]json.RawMessage(nil), h.calls...)
}
