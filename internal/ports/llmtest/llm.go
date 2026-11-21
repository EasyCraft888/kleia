// Package llmtest fournit un faux LLM scénarisé pour les tests du domaine :
// un scénario décrit, tour par tour, ce que le modèle répond (texte, appels
// d'outils, erreurs), et le faux LLM enregistre les requêtes reçues.
package llmtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrScenarioExhausted est renvoyée par Complete quand le scénario n'a plus de
// tour à jouer.
var ErrScenarioExhausted = errors.New("llmtest : scénario épuisé")

// Turn est la réponse du modèle à une requête.
type Turn struct {
	Events []ports.Event // émis dans l'ordre
	Err    error         // renvoyée par Complete, sans flux
	// Block suspend le flux après les événements jusqu'à l'annulation du
	// contexte, puis le termine par Done{StopCancelled}.
	Block bool
}

// Text est un tour qui répond par du texte, découpé en morceaux.
func Text(chunks ...string) Turn {
	events := make([]ports.Event, 0, len(chunks)+1)
	for _, c := range chunks {
		events = append(events, ports.TextDelta{Text: c})
	}
	return Turn{Events: append(events, ports.Done{Reason: ports.StopEndTurn, Usage: ports.Usage{InputTokens: 10, OutputTokens: 5}})}
}

// Calls est un tour qui demande un ou plusieurs appels d'outils, précédés
// d'un texte facultatif.
func Calls(text string, calls ...ports.ToolCall) Turn {
	var events []ports.Event
	if text != "" {
		events = append(events, ports.TextDelta{Text: text})
	}
	for _, c := range calls {
		events = append(events, c)
	}
	return Turn{Events: append(events, ports.Done{Reason: ports.StopToolUse, Usage: ports.Usage{InputTokens: 10, OutputTokens: 5}})}
}

// Call construit un appel d'outil.
func Call(id, name, args string) ports.ToolCall {
	return ports.ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}
}

// Fail est un tour dont le flux se termine sur une erreur.
func Fail(err error, retryable bool) Turn {
	return Turn{Events: []ports.Event{ports.Failure{Err: err, Retryable: retryable}}}
}

// Refuse est un tour où Complete échoue immédiatement.
func Refuse(err error) Turn {
	return Turn{Err: err}
}

// Hang est un tour qui émet ses événements puis attend l'annulation.
func Hang(events ...ports.Event) Turn {
	return Turn{Events: events, Block: true}
}

// LLM est un faux LLM scénarisé, sûr pour un usage concurrent.
type LLM struct {
	mu       sync.Mutex
	turns    []Turn
	requests []ports.Request
	caps     ports.Capabilities
}

// New crée un faux LLM qui joue les tours dans l'ordre. Par défaut, il gère
// les outils et les images, avec une fenêtre de contexte de 200 000 tokens.
func New(turns ...Turn) *LLM {
	return &LLM{turns: turns, caps: ports.Capabilities{Tools: true, Images: true, ContextWindow: 200_000}}
}

// WithCapabilities remplace les capacités annoncées.
func (l *LLM) WithCapabilities(c ports.Capabilities) *LLM {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.caps = c
	return l
}

// Push ajoute des tours à la fin du scénario.
func (l *LLM) Push(turns ...Turn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.turns = append(l.turns, turns...)
}

// Capabilities implémente ports.LLM.
func (l *LLM) Capabilities() ports.Capabilities {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.caps
}

// Complete implémente ports.LLM.
func (l *LLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	l.mu.Lock()
	l.requests = append(l.requests, clone(req))
	if len(l.turns) == 0 {
		l.mu.Unlock()
		return nil, ErrScenarioExhausted
	}
	turn := l.turns[0]
	l.turns = l.turns[1:]
	l.mu.Unlock()

	if turn.Err != nil {
		return nil, fmt.Errorf("llmtest : %w", turn.Err)
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		for _, e := range turn.Events {
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
		if turn.Block {
			<-ctx.Done()
			select {
			case out <- ports.Done{Reason: ports.StopCancelled}:
			default:
			}
		}
	}()
	return out, nil
}

// Requests renvoie une copie des requêtes reçues.
func (l *LLM) Requests() []ports.Request {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.requests)
}

// LastRequest renvoie la dernière requête reçue.
func (l *LLM) LastRequest() (ports.Request, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.requests) == 0 {
		return ports.Request{}, false
	}
	return l.requests[len(l.requests)-1], true
}

// Remaining renvoie le nombre de tours restant à jouer.
func (l *LLM) Remaining() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.turns)
}

// clone copie les tranches de la requête, pour que les modifications
// ultérieures de l'historique par l'appelant n'altèrent pas l'enregistrement.
func clone(req ports.Request) ports.Request {
	req.Messages = slices.Clone(req.Messages)
	for i := range req.Messages {
		req.Messages[i].Parts = slices.Clone(req.Messages[i].Parts)
	}
	req.Tools = slices.Clone(req.Tools)
	return req
}
