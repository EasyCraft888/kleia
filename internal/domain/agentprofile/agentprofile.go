// Package agentprofile is the format of an agent profile (ADR 0061): a
// reusable sub-agent, written as a Markdown file whose YAML front matter
// gives its name, description, tools and optional model, and whose body is
// its system prompt, like a skill (ADR 0017). It parses and checks a
// profile; it reads no disk: the files come from the embedded standard
// catalog or from the user's agents folder (E39-3).
//
// Every refusal is an *errcode.Error, never human text.
package agentprofile

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Limits of a profile, in characters (the file in bytes).
const (
	MaxDescription = 200
	MaxPrompt      = 8000
	MaxSize        = 64 << 10 // room for a prompt at its limit in any script
)

// Field names, the "field" parameter of agent_profile.too_long.
const (
	FieldProfile     = "profile"
	FieldDescription = "description"
	FieldPrompt      = "prompt"
)

// Profile is a parsed agent profile, as the port of the user's agents
// holds it.
type Profile = ports.AgentProfile

// namePattern is the form of an agent's name: the one of a sub-agent's
// name (ADR 0057).
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidName reports whether name is a valid agent name: a lowercase slug of
// at most 32 characters.
func ValidName(name string) bool { return namePattern.MatchString(name) }

// frontMatter is the front matter of a profile; any other key is refused.
type frontMatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tools       []string `yaml:"tools"`
	Model       string   `yaml:"model,omitempty"`
}

// Parse reads a profile and checks what it holds on its own: its format,
// name, description, prompt, tools listed and model. Whether its tools
// exist or may be given is Validate's.
func Parse(content []byte) (Profile, error) {
	if len(content) > MaxSize {
		return Profile{}, refuse(errcode.AgentProfileTooLong, "field", FieldProfile, "max", fmt.Sprint(MaxSize))
	}
	if !utf8.Valid(content) {
		return Profile{}, refuse(errcode.AgentProfileInvalidFormat)
	}
	front, body, ok := skill.Split(content)
	if !ok {
		return Profile{}, refuse(errcode.AgentProfileInvalidFormat)
	}
	var fm frontMatter
	dec := yaml.NewDecoder(strings.NewReader(front))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil {
		return Profile{}, refuse(errcode.AgentProfileInvalidFormat)
	}
	p := Profile{
		Name:        strings.TrimSpace(fm.Name),
		Description: strings.TrimSpace(fm.Description),
		Prompt:      strings.TrimSpace(body),
		Tools:       fm.Tools,
		Model:       strings.TrimSpace(fm.Model),
	}
	if err := check(p); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// Format writes a profile as Parse reads it: its front matter (the model
// only when it has one), then its prompt.
func Format(p Profile) ([]byte, error) {
	front, err := yaml.Marshal(frontMatter{Name: p.Name, Description: p.Description, Tools: p.Tools, Model: p.Model})
	if err != nil {
		return nil, fmt.Errorf("agent profile: %w", err)
	}
	return []byte("---\n" + string(front) + "---\n" + strings.TrimSpace(p.Prompt) + "\n"), nil
}

// Validate checks a profile against the tools of the assistant: known
// tells whether a tool exists (nil: every tool does), forbidden are the
// tools a sub-agent never gets. What Parse checks is checked again.
func Validate(p Profile, known func(string) bool, forbidden []string) error {
	if err := check(p); err != nil {
		return err
	}
	for _, t := range p.Tools {
		if slices.Contains(forbidden, t) {
			return refuse(errcode.AgentProfileForbiddenTool, "tool", t)
		}
		if known != nil && !known(t) {
			return refuse(errcode.AgentProfileUnknownTool, "tool", t)
		}
	}
	return nil
}

// check refuses what is wrong in a profile on its own.
func check(p Profile) error {
	switch {
	case !ValidName(p.Name):
		return refuse(errcode.AgentProfileInvalidName, "name", p.Name)
	case strings.TrimSpace(p.Description) == "":
		return refuse(errcode.AgentProfileMissingDescription)
	case utf8.RuneCountInString(p.Description) > MaxDescription:
		return refuse(errcode.AgentProfileTooLong, "field", FieldDescription, "max", fmt.Sprint(MaxDescription))
	case strings.TrimSpace(p.Prompt) == "":
		return refuse(errcode.AgentProfileMissingPrompt)
	case utf8.RuneCountInString(p.Prompt) > MaxPrompt:
		return refuse(errcode.AgentProfileTooLong, "field", FieldPrompt, "max", fmt.Sprint(MaxPrompt))
	case len(p.Tools) == 0:
		return refuse(errcode.AgentProfileNoTools)
	case p.Model != "" && !validModel(p.Model):
		return refuse(errcode.AgentProfileInvalidModel, "model", p.Model)
	}
	for _, t := range p.Tools {
		if strings.TrimSpace(t) == "" || strings.ContainsAny(t, " \t\n") {
			return refuse(errcode.AgentProfileInvalidFormat)
		}
	}
	return nil
}

// validModel: "<provider>/<model>", both parts non-empty, no blank.
func validModel(id string) bool {
	provider, model, ok := strings.Cut(id, "/")
	return ok && provider != "" && model != "" && !strings.ContainsAny(id, " \t\n")
}

func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("agent profile: %w", errcode.New(code, params...))
}
