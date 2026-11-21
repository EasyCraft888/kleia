// Package askuser is the core tool ask_user: the agent asks the user for
// structured input in the middle of a task, through a generated form
// (ADR 0009, E7-13). The answer has user provenance: it never taints the
// conversation.
package askuser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// Name is the tool's name (tool names are "prefix.name").
const Name = "core.ask_user"

// Timeout is how long a question may wait for its answer.
const Timeout = 12 * time.Hour

const inputSchema = `{
  "type": "object",
  "required": ["message", "schema"],
  "properties": {
    "message": {"type": "string", "minLength": 1, "description": "The question, shown to the user as is."},
    "schema": {"type": "object", "description": "A flat JSON Schema object of the fields to fill: string, number, integer, boolean or enum fields, with title, description, default and the constraints minimum, maximum, minLength, maxLength, pattern, format (email, uri, date, date-time). No secret field."}
  },
  "additionalProperties": false
}`

// Handler is the ask_user tool.
type Handler struct {
	questioner ports.Questioner
}

// New creates the tool.
func New(q ports.Questioner) *Handler {
	return &Handler{questioner: q}
}

// Spec implements command.Handler.
func (h *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name,
		Description: "Ask the user for structured input when you need information only they have. " +
			"The answer is {\"action\": \"accept\", \"content\": {...}}, {\"action\": \"decline\"} or {\"action\": \"cancel\"}.",
		InputSchema: json.RawMessage(inputSchema),
		Timeout:     Timeout,
	}
}

// Effects implements command.Handler: asking changes nothing outside the
// conversation, and the answer comes from the user.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

var allowed = map[string]bool{
	"type": true, "title": true, "description": true, "default": true, "enum": true,
	"minimum": true, "maximum": true, "minLength": true, "maxLength": true, "pattern": true, "format": true,
}

var fieldTypes = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true}

// CheckElicitation refuses a schema outside the MCP elicitation subset: a
// flat object of primitive or enum fields, no secret.
func CheckElicitation(raw json.RawMessage) error {
	var s struct {
		Type       string                    `json:"type"`
		Properties map[string]map[string]any `json:"properties"`
		Required   []string                  `json:"required"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("ask_user: unreadable schema: %w", command.ErrInvalidArgs)
	}
	var top map[string]any
	_ = json.Unmarshal(raw, &top)
	for k := range top {
		if k != "type" && k != "properties" && k != "required" && k != "title" && k != "description" && k != "$schema" {
			return fmt.Errorf("ask_user: unsupported keyword %q: %w", k, command.ErrInvalidArgs)
		}
	}
	if s.Type != "object" || len(s.Properties) == 0 {
		return fmt.Errorf("ask_user: the schema must be an object with fields: %w", command.ErrInvalidArgs)
	}
	names := make([]string, 0, len(s.Properties))
	for name := range s.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		field := s.Properties[name]
		for k := range field {
			if !allowed[k] {
				return fmt.Errorf("ask_user: field %s: unsupported keyword %q: %w", name, k, command.ErrInvalidArgs)
			}
		}
		typ, _ := field["type"].(string)
		if !fieldTypes[typ] && field["enum"] == nil {
			return fmt.Errorf("ask_user: field %s: unsupported type %q: %w", name, typ, command.ErrInvalidArgs)
		}
		if field["format"] == "password" {
			return fmt.Errorf("ask_user: field %s: a secret cannot be asked for: %w", name, command.ErrInvalidArgs)
		}
	}
	if _, err := schemaform.Compile("ask_user", raw); err != nil {
		return fmt.Errorf("ask_user: %w: %w", err, command.ErrInvalidArgs)
	}
	return nil
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type result struct {
	Action  ports.QuestionAction `json:"action"`
	Content json.RawMessage      `json:"content,omitempty"`
}

// Run implements command.Handler.
func (h *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Message string          `json:"message"`
		Schema  json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("ask_user: %w", command.ErrInvalidArgs)
	}
	if err := CheckElicitation(in.Schema); err != nil {
		return command.Output{}, err
	}
	inv, _ := command.InvocationFrom(ctx)
	answer, err := h.questioner.Ask(ctx, ports.Question{
		ID: newID(), Conversation: inv.Conversation, Chain: inv.Chain, Contaminated: inv.Contaminated,
		Message: in.Message, Schema: in.Schema,
	})
	if err != nil {
		if ctx.Err() != nil {
			return command.Output{}, fmt.Errorf("ask_user: %w", ctx.Err())
		}
		return command.Output{}, fmt.Errorf("ask_user: %w", err)
	}
	out := result{Action: answer.Action}
	switch answer.Action {
	case ports.QuestionAccept:
		// The backend validates the answer again: it is the authority.
		schema, err := schemaform.Compile("ask_user", in.Schema)
		if err != nil {
			return command.Output{}, fmt.Errorf("ask_user: %w", err)
		}
		fields, err := schemaform.Validate(schema, answer.Content)
		if err != nil || fields != nil {
			return command.Output{}, errors.New("ask_user: the answer does not match the schema")
		}
		out.Content = answer.Content
	case ports.QuestionDecline, ports.QuestionCancel:
	default:
		out.Action = ports.QuestionCancel
	}
	text, err := json.Marshal(out)
	if err != nil {
		return command.Output{}, fmt.Errorf("ask_user: %w", err)
	}
	return command.Output{Text: string(text)}, nil
}
