package wails

import (
	"context"
	"time"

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
