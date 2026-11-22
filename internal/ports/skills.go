package ports

import (
	"context"
	"time"
)

// SkillStore is the port of the user's skills (E18, ADR 0017): folders of
// instructions and text resources that the assistant loads on demand. The
// first adapter keeps them under the application's data folder.
//
// Every refusal is an *errcode.Error with its parameters (skills.not_found,
// skills.duplicate, skills.invalid_name, skills.missing_manifest,
// skills.invalid_manifest, skills.invalid_file, skills.too_large), never
// human text.
type SkillStore interface {
	// List returns every valid skill, by name. A folder that breaks the
	// format is left out.
	List(ctx context.Context) ([]SkillInfo, error)
	// Get returns a skill with its instructions and its resources.
	Get(ctx context.Context, name string) (Skill, error)
	// Create adds a skill from its files; its name is the one of its
	// manifest, and must be free.
	Create(ctx context.Context, s NewSkill) (SkillInfo, error)
	// Update replaces every file of the skill name. The manifest may give it
	// a new name, which must be free; origin and enabled state are kept.
	Update(ctx context.Context, name string, files []SkillFile) (SkillInfo, error)
	// Delete removes a skill and its state.
	Delete(ctx context.Context, name string) error
	// SetEnabled enables or disables a skill; the state survives a restart.
	SetEnabled(ctx context.Context, name string, enabled bool) error
}

// SkillOrigin tells where a skill comes from: its provenance (ADR 0017).
type SkillOrigin string

// Origins of a skill.
const (
	// SkillCreated: written by the user in Kleia, trusted as user text.
	SkillCreated SkillOrigin = "created"
	// SkillImported: brought in from a folder or an archive, or found in the
	// skills folder without Kleia's state; external content.
	SkillImported SkillOrigin = "imported"
)

// SkillManifest is the front matter of SKILL.md that Kleia reads.
type SkillManifest struct {
	Name        string
	Description string
	Version     string
	// AllowedTools are the tools the skill says it expects: shown to the
	// user, never a grant (ADR 0017).
	AllowedTools []string
}

// SkillInfo is a skill as listed: its manifest and Kleia's state.
type SkillInfo struct {
	Manifest SkillManifest
	Enabled  bool
	Origin   SkillOrigin
	// Source is the file or folder an imported skill came from ("" if
	// unknown); ImportedAt is when it was imported (zero if unknown).
	Source     string
	ImportedAt time.Time
	// Resources are the paths of the resource files, slash-separated,
	// sorted.
	Resources []string
	// Size is the size of every file of the skill, in bytes.
	Size int64
}

// Skill is a skill with its content.
type Skill struct {
	SkillInfo
	// Manifest is the whole SKILL.md file, front matter included.
	ManifestFile string
	// Instructions is the body of SKILL.md, after the front matter.
	Instructions string
	// Files are the resource files, by path.
	Files []SkillFile
}

// SkillFile is one file of a skill: a slash-separated path relative to the
// skill's folder ("SKILL.md", "references/template.md") and its bytes.
type SkillFile struct {
	Path    string
	Content []byte
}

// NewSkill is a skill to add: its files, SKILL.md included, and its state.
type NewSkill struct {
	Files      []SkillFile
	Origin     SkillOrigin
	Source     string
	ImportedAt time.Time
	Enabled    bool
}
