package wails

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/ports"
)

// SkillsChangedEvent is emitted after every change of the skills, by the
// interface or by hand-free writes of the store: every mounted skills view
// refetches.
const SkillsChangedEvent = "skills:changed"

// SkillView is a skill of the Skills section of the settings (E18-5).
type SkillView struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	Enabled      bool     `json:"enabled"`
	Origin       string   `json:"origin"` // created or imported
	Source       string   `json:"source"`
	ImportedAt   string   `json:"importedAt"` // RFC 3339, "" if unknown
	AllowedTools []string `json:"allowedTools"`
	Resources    []string `json:"resources"`
}

// SkillsService exposes the user's skills to the interface. Listing,
// enabling and deleting are user actions: they reach the store directly,
// outside the agent loop, and are not journaled. Refusals are error codes
// (skills.not_found, skills.invalid_name…).
type SkillsService struct {
	store ports.SkillStore
}

// NewSkillsService creates the service.
func NewSkillsService(store ports.SkillStore) *SkillsService {
	return &SkillsService{store: store}
}

// List returns every skill, by name.
func (s *SkillsService) List(ctx context.Context) ([]SkillView, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]SkillView, 0, len(list))
	for _, i := range list {
		out = append(out, skillView(i))
	}
	return out, nil
}

// SetEnabled enables or disables a skill, from the next message.
func (s *SkillsService) SetEnabled(ctx context.Context, name string, enabled bool) error {
	return fail(s.store.SetEnabled(ctx, name, enabled))
}

// Delete removes a skill for good.
func (s *SkillsService) Delete(ctx context.Context, name string) error {
	return fail(s.store.Delete(ctx, name))
}

// SkillFileText is a resource file of a skill, as text.
type SkillFileText struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillDetail is a skill opened in the editor (E18-6).
type SkillDetail struct {
	SkillView
	Instructions string          `json:"instructions"`
	Files        []SkillFileText `json:"files"`
}

// SkillDraft is what the editor saves: the fields of the form and every
// resource file the skill keeps.
type SkillDraft struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Version      string          `json:"version"`
	Instructions string          `json:"instructions"`
	Files        []SkillFileText `json:"files"`
}

// Get returns a skill with its instructions and resources, for the editor.
func (s *SkillsService) Get(ctx context.Context, name string) (SkillDetail, error) {
	sk, err := s.store.Get(ctx, name)
	if err != nil {
		return SkillDetail{}, fail(err)
	}
	d := SkillDetail{SkillView: skillView(sk.SkillInfo), Instructions: sk.Instructions, Files: []SkillFileText{}}
	for _, f := range sk.Files {
		d.Files = append(d.Files, SkillFileText{Path: f.Path, Content: string(f.Content)})
	}
	return d, nil
}

// Save creates a skill (original "") or replaces the skill original with
// the draft; a new name renames it. A created skill is the user's own text,
// enabled at once; an edited one keeps its origin, its state and the other
// keys of its front matter. Refusals are the store's codes, whose
// parameters name the field at fault.
func (s *SkillsService) Save(ctx context.Context, original string, draft SkillDraft) (SkillView, error) {
	previous := ""
	if original != "" {
		sk, err := s.store.Get(ctx, original)
		if err != nil {
			return SkillView{}, fail(err)
		}
		previous = sk.ManifestFile
	}
	manifest, err := skill.Compose(previous, draft.Name, draft.Description, draft.Version, draft.Instructions)
	if err != nil {
		return SkillView{}, fail(err)
	}
	files := []ports.SkillFile{{Path: skill.ManifestFile, Content: manifest}}
	for _, f := range draft.Files {
		files = append(files, ports.SkillFile{Path: f.Path, Content: []byte(f.Content)})
	}
	var info ports.SkillInfo
	if original == "" {
		info, err = s.store.Create(ctx, ports.NewSkill{Files: files, Origin: ports.SkillCreated, Enabled: true})
	} else {
		info, err = s.store.Update(ctx, original, files)
	}
	if err != nil {
		return SkillView{}, fail(err)
	}
	return skillView(info), nil
}

func skillView(i ports.SkillInfo) SkillView {
	v := SkillView{
		Name:         i.Manifest.Name,
		Description:  i.Manifest.Description,
		Version:      i.Manifest.Version,
		Enabled:      i.Enabled,
		Origin:       string(i.Origin),
		Source:       i.Source,
		AllowedTools: append([]string{}, i.Manifest.AllowedTools...),
		Resources:    append([]string{}, i.Resources...),
	}
	if !i.ImportedAt.IsZero() {
		v.ImportedAt = i.ImportedAt.UTC().Format(time.RFC3339)
	}
	return v
}
