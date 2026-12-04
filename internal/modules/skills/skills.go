// Package skills is the core tool skills.load (E18-3, ADR 0017): it returns
// the instructions of one enabled skill and the list of its resources, or
// one resource when a path is given. It is read-only and goes through the
// security core like any tool.
package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Name is the tool's name.
const Name = skill.LoadTool

const inputSchema = `{
  "type": "object",
  "required": ["name"],
  "properties": {
    "name": {"type": "string", "minLength": 1, "maxLength": 64, "description": "The name of the skill, as listed in the index."},
    "resource": {"type": "string", "minLength": 1, "description": "The path of one resource of the skill, as listed when it was loaded."}
  },
  "additionalProperties": false
}`

// Handler is the skills.load tool.
type Handler struct {
	store ports.SkillStore
}

// New creates the tool.
func New(store ports.SkillStore) *Handler {
	return &Handler{store: store}
}

// Defaults are the default levels of the tool, under the user's rules:
// loading a skill only reads text, it runs on its own.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{{Pattern: Name, Level: ports.LevelAuto}}
}

// Spec implements command.Handler.
func (h *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name,
		Description: "Load one of the user's skills, listed in the system prompt: returns its instructions and the paths of its resources. " +
			"With a resource path, returns that file of the skill.",
		InputSchema: json.RawMessage(inputSchema),
		Activity:    &command.Activity{Object: "name"},
	}
}

// Effects implements command.Handler: loading reads text and changes
// nothing.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted, Source: ports.SourceImportedSkill}
}

type args struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
}

// Data is the structured data of a load, for its view (ADR 0011).
type Data struct {
	Name     string            `json:"name"`
	Resource string            `json:"resource,omitempty"`
	Origin   ports.SkillOrigin `json:"origin"`
}

// Run implements command.Handler.
func (h *Handler) Run(ctx context.Context, raw json.RawMessage) (command.Output, error) {
	var a args
	if err := json.Unmarshal(raw, &a); err != nil {
		return command.Output{}, fmt.Errorf("%w: %w", command.ErrInvalidArgs, err)
	}
	s, err := h.store.Get(ctx, a.Name)
	if err != nil {
		return command.Output{}, fmt.Errorf("skills.load: %w", err)
	}
	if !s.Enabled {
		return command.Output{}, fmt.Errorf("skills.load: %w", errcode.New(errcode.SkillsDisabled, "name", a.Name))
	}
	data, err := json.Marshal(Data{Name: s.Manifest.Name, Resource: a.Resource, Origin: s.Origin})
	if err != nil {
		return command.Output{}, fmt.Errorf("skills.load: %w", err)
	}
	// An imported skill is external content, enabled or not: its text
	// taints the conversation, so side-effect tools ask again (ADR 0017,
	// ADR 0012). A skill the user wrote is user text.
	external := s.Origin != ports.SkillCreated
	text := ""
	if a.Resource == "" {
		text = Text(s)
	} else {
		found := false
		for _, f := range s.Files {
			if f.Path == a.Resource {
				text, found = string(f.Content), true
			}
		}
		if !found {
			return command.Output{}, fmt.Errorf("skills.load: %w", errcode.New(errcode.SkillsUnknownResource, "name", a.Name, "path", a.Resource))
		}
	}
	// A skill too large for what remains of the context window is refused,
	// never truncated (E18-9).
	if remaining, ok := skill.Budget(ctx); ok && skill.Tokens(text) > remaining {
		return command.Output{}, fmt.Errorf("skills.load: %w", errcode.New(errcode.SkillsContextExceeded,
			"name", a.Name, "tokens", strconv.Itoa(skill.Tokens(text)), "remaining", strconv.Itoa(remaining)))
	}
	return command.Output{Text: text, Data: data, External: external}, nil
}

// Text is what the model reads when it loads a skill: its instructions,
// then the paths of its resources.
func Text(s ports.Skill) string {
	var b strings.Builder
	b.WriteString("# Skill " + s.Manifest.Name + "\n\n")
	b.WriteString(strings.TrimSpace(s.Instructions) + "\n")
	if len(s.Resources) > 0 {
		b.WriteString("\nResources (load one with " + Name + ", its name and the path):\n")
		for _, p := range s.Resources {
			b.WriteString("- " + p + "\n")
		}
	}
	return b.String()
}
