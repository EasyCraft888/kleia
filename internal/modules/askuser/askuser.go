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
    "schema": {"type": "object", "description": "A JSON Schema object of the fields to fill. Fields: string (formats email, uri, date, date-time), number, integer, boolean, enum; arrays of those (items.enum gives a multi-select; minItems, maxItems, uniqueItems); one level of object fields as sections; arrays of objects of primitive fields as repeated groups (top level). Conditional fields, top level only: \"allOf\": [{\"if\": {\"properties\": {\"<enum or boolean field>\": {\"const\": <value>}}, \"required\": [\"<that field>\"]}, \"then\": {\"properties\": {<new primitive fields>}, \"required\": [...]}}], no else, no additionalProperties false. Keywords: title, description, default, required, minimum, maximum, minLength, maxLength, pattern. No secret field. Example: {\"type\":\"object\",\"required\":[\"room\"],\"properties\":{\"room\":{\"type\":\"string\",\"enum\":[\"A\",\"B\"]},\"tags\":{\"type\":\"array\",\"items\":{\"type\":\"string\",\"enum\":[\"x\",\"y\"]}}}}"},
    "ui": {"type": "object", "description": "Optional presentation hints mirroring the schema: {\"order\": [field names], \"fields\": {\"<field>\": {\"widget\": \"textarea\" (free string) | \"radio\" | \"select\" (enum) | \"checkboxes\" (array of enum values), \"placeholder\": \"…\" (free string or number, 200 characters at most)}, \"<section>\": {\"order\": […], \"fields\": {…}}, \"<group>\": {\"items\": {\"order\": […], \"fields\": {…}}}}}."}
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
		Activity:    &command.Activity{Object: "message"},
		Timeout:     Timeout,
	}
}

// Effects implements command.Handler: asking changes nothing outside the
// conversation, and the answer comes from the user.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// CheckQuestion refuses a schema the form cannot show: outside the shared
// form subset (ADR 0009, ADR 0050), without any field, with a secret field
// anywhere, or with presentation hints (ui) that do not fit it. The error names the path and the keyword, so the model
// can fix its schema.
func CheckQuestion(raw, ui json.RawMessage) error {
	if err := schemaform.CheckSubset(raw); err != nil {
		return fmt.Errorf("ask_user: %w: %w", err, command.ErrInvalidArgs)
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &s); err != nil || len(s.Properties) == 0 {
		return fmt.Errorf("ask_user: the schema must be an object with fields: %w", command.ErrInvalidArgs)
	}
	if secrets := schemaform.Secrets(raw); len(secrets) > 0 {
		return fmt.Errorf("ask_user: field %s: a secret cannot be asked for: %w", secrets[0], command.ErrInvalidArgs)
	}
	if _, err := schemaform.Compile("ask_user", raw); err != nil {
		return fmt.Errorf("ask_user: %w: %w", err, command.ErrInvalidArgs)
	}
	if err := schemaform.CheckUI(raw, ui); err != nil {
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
		UI      json.RawMessage `json:"ui"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("ask_user: %w", command.ErrInvalidArgs)
	}
	if err := CheckQuestion(in.Schema, in.UI); err != nil {
		return command.Output{}, err
	}
	inv, _ := command.InvocationFrom(ctx)
	answer, err := h.questioner.Ask(ctx, ports.Question{
		ID: newID(), Conversation: inv.Conversation, Chain: inv.Chain, Contaminated: inv.Contaminated,
		Message: in.Message, Schema: in.Schema, UI: in.UI,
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
