package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
)

// Config règle la boucle de l'agent.
type Config struct {
	Model       string
	System      string
	MaxTokens   int
	Temperature *float64
}

// Agent exécute la boucle de l'agent. Un même Agent sert plusieurs
// conversations ; une conversation ne doit recevoir qu'un Send à la fois.
type Agent struct {
	llm ports.LLM
	cfg Config
	now func() time.Time
}

// New crée un agent.
func New(llm ports.LLM, cfg Config) (*Agent, error) {
	if llm == nil {
		return nil, errors.New("agent : LLM absent")
	}
	return &Agent{llm: llm, cfg: cfg, now: time.Now}, nil
}

// Send ajoute le message de l'utilisateur à la conversation et fait tourner la
// boucle jusqu'à la réponse du modèle, ajoutée elle aussi à l'historique.
func (a *Agent) Send(ctx context.Context, conv *ports.Conversation, text string) error {
	if conv == nil {
		return errors.New("agent : conversation absente")
	}
	conversation.Append(conv, conversation.UserMessage(text), a.now())

	reply, err := a.complete(ctx, a.request(conv))
	if err != nil {
		return err
	}
	conversation.Append(conv, reply.message(), a.now())
	return nil
}

func (a *Agent) request(conv *ports.Conversation) ports.Request {
	return ports.Request{
		Model:       a.cfg.Model,
		System:      a.cfg.System,
		Messages:    conv.Messages,
		MaxTokens:   a.cfg.MaxTokens,
		Temperature: a.cfg.Temperature,
	}
}

// reply est la réponse complète du modèle à une requête.
type reply struct {
	text  strings.Builder
	calls []ports.ToolCall
	done  ports.Done
}

func (r *reply) message() ports.Message {
	var parts []ports.Part
	if r.text.Len() > 0 {
		parts = append(parts, ports.TextPart{Text: r.text.String()})
	}
	for _, c := range r.calls {
		parts = append(parts, ports.ToolCallPart(c))
	}
	return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: parts}
}

// complete appelle le modèle et lit le flux jusqu'à sa fin.
func (a *Agent) complete(ctx context.Context, req ports.Request) (*reply, error) {
	events, err := a.llm.Complete(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("agent : appel du modèle : %w", err)
	}
	r := &reply{}
	for e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			r.text.WriteString(e.Text)
		case ports.ToolCall:
			r.calls = append(r.calls, e)
		case ports.Done:
			r.done = e
		case ports.Failure:
			return nil, fmt.Errorf("agent : réponse du modèle : %w", e.Err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("agent : %w", err)
	}
	return r, nil
}
