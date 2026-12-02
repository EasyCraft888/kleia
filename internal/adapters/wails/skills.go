package wails

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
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
	store        ports.SkillStore
	dependencies SkillsDeps

	mu      sync.Mutex
	pending map[string]pendingImport
}

// SkillsDeps are what an import needs (E18-7); all optional for a service
// that does not import.
type SkillsDeps struct {
	// Pick asks the user for a folder or an archive with the native picker;
	// "" when the user cancels.
	Pick func() (string, error)
	// Read reads the files of a folder or an archive, nothing written.
	Read func(path string) ([]ports.SkillFile, error)
	// Name is the source an imported skill shows (the file name).
	Name func(path string) string
	Now  func() time.Time
}

type pendingImport struct {
	files  []ports.SkillFile
	source string
}

// NewSkillsService creates the service.
func NewSkillsService(store ports.SkillStore, dependencies ...SkillsDeps) *SkillsService {
	service := &SkillsService{store: store, pending: map[string]pendingImport{}}
	if len(dependencies) > 0 {
		service.dependencies = dependencies[0]
	}
	if service.dependencies.Now == nil {
		service.dependencies.Now = time.Now
	}
	return service
}

// SkillImport is the review of a skill before it is imported: what it
// says, what it holds. Token names it for Import or Discard; it is "" when
// the user cancelled the picker.
type SkillImport struct {
	Token        string   `json:"token"`
	Source       string   `json:"source"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	AllowedTools []string `json:"allowedTools"`
	Instructions string   `json:"instructions"`
	Files        []string `json:"files"`
}

// Review opens the native picker, reads the chosen folder or archive and
// checks it, without writing anything. An invalid or oversized skill is
// refused with its error code; a name already taken with skills.duplicate.
func (service *SkillsService) Review(ctx context.Context) (SkillImport, error) {
	if service.dependencies.Pick == nil || service.dependencies.Read == nil {
		return SkillImport{}, fail(errcode.New(errcode.Internal))
	}
	path, err := service.dependencies.Pick()
	if err != nil {
		return SkillImport{}, fail(err)
	}
	if path == "" {
		return SkillImport{}, nil
	}
	files, err := service.dependencies.Read(path)
	if err != nil {
		return SkillImport{}, fail(err)
	}
	skillPackage, err := skill.Parse(files)
	if err != nil {
		return SkillImport{}, fail(err)
	}
	if _, err := service.store.Get(ctx, skillPackage.Manifest.Name); err == nil {
		return SkillImport{}, fail(errcode.New(errcode.SkillsDuplicate, "name", skillPackage.Manifest.Name))
	}
	source := path
	if service.dependencies.Name != nil {
		source = service.dependencies.Name(path)
	}
	token := newToken()
	service.mu.Lock()
	service.pending[token] = pendingImport{files: files, source: source}
	service.mu.Unlock()
	return SkillImport{
		Token: token, Source: source,
		Name: skillPackage.Manifest.Name, Description: skillPackage.Manifest.Description, Version: skillPackage.Manifest.Version,
		AllowedTools: append([]string{}, skillPackage.Manifest.AllowedTools...),
		Instructions: skillPackage.Instructions,
		Files:        append([]string{skill.ManifestFile}, skillPackage.Paths()...),
	}, nil
}

// Import adds the reviewed skill, disabled, with the imported origin, its
// source and today's date. A token is used once.
func (service *SkillsService) Import(ctx context.Context, token string) (SkillView, error) {
	service.mu.Lock()
	pending, ok := service.pending[token]
	delete(service.pending, token)
	service.mu.Unlock()
	if !ok {
		return SkillView{}, fail(errcode.New(errcode.SkillsNotFound, "name", ""))
	}
	info, err := service.store.Create(ctx, ports.NewSkill{
		Files: pending.files, Origin: ports.SkillImported, Source: pending.source, ImportedAt: service.dependencies.Now(), Enabled: false,
	})
	if err != nil {
		return SkillView{}, fail(err)
	}
	return skillView(info), nil
}

// Discard drops a reviewed skill the user did not import.
func (service *SkillsService) Discard(token string) {
	service.mu.Lock()
	delete(service.pending, token)
	service.mu.Unlock()
}

func newToken() string {
	var random [12]byte
	_, _ = rand.Read(random[:])
	return hex.EncodeToString(random[:])
}

// List returns every skill, by name.
func (service *SkillsService) List(ctx context.Context) ([]SkillView, error) {
	list, err := service.store.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]SkillView, 0, len(list))
	for _, info := range list {
		out = append(out, skillView(info))
	}
	return out, nil
}

// SetEnabled enables or disables a skill, from the next message.
func (service *SkillsService) SetEnabled(ctx context.Context, name string, enabled bool) error {
	return fail(service.store.SetEnabled(ctx, name, enabled))
}

// Delete removes a skill for good.
func (service *SkillsService) Delete(ctx context.Context, name string) error {
	return fail(service.store.Delete(ctx, name))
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
func (service *SkillsService) Get(ctx context.Context, name string) (SkillDetail, error) {
	stored, err := service.store.Get(ctx, name)
	if err != nil {
		return SkillDetail{}, fail(err)
	}
	detail := SkillDetail{SkillView: skillView(stored.SkillInfo), Instructions: stored.Instructions, Files: []SkillFileText{}}
	for _, file := range stored.Files {
		detail.Files = append(detail.Files, SkillFileText{Path: file.Path, Content: string(file.Content)})
	}
	return detail, nil
}

// Save creates a skill (original "") or replaces the skill original with
// the draft; a new name renames it. A created skill is the user's own text,
// enabled at once; an edited one keeps its origin, its state and the other
// keys of its front matter. Refusals are the store's codes, whose
// parameters name the field at fault.
func (service *SkillsService) Save(ctx context.Context, original string, draft SkillDraft) (SkillView, error) {
	previous := ""
	if original != "" {
		stored, err := service.store.Get(ctx, original)
		if err != nil {
			return SkillView{}, fail(err)
		}
		previous = stored.ManifestFile
	}
	manifest, err := skill.Compose(previous, draft.Name, draft.Description, draft.Version, draft.Instructions)
	if err != nil {
		return SkillView{}, fail(err)
	}
	files := []ports.SkillFile{{Path: skill.ManifestFile, Content: manifest}}
	for _, file := range draft.Files {
		files = append(files, ports.SkillFile{Path: file.Path, Content: []byte(file.Content)})
	}
	var info ports.SkillInfo
	if original == "" {
		info, err = service.store.Create(ctx, ports.NewSkill{Files: files, Origin: ports.SkillCreated, Enabled: true})
	} else {
		info, err = service.store.Update(ctx, original, files)
	}
	if err != nil {
		return SkillView{}, fail(err)
	}
	return skillView(info), nil
}

func skillView(info ports.SkillInfo) SkillView {
	view := SkillView{
		Name:         info.Manifest.Name,
		Description:  info.Manifest.Description,
		Version:      info.Manifest.Version,
		Enabled:      info.Enabled,
		Origin:       string(info.Origin),
		Source:       info.Source,
		AllowedTools: append([]string{}, info.Manifest.AllowedTools...),
		Resources:    append([]string{}, info.Resources...),
	}
	if !info.ImportedAt.IsZero() {
		view.ImportedAt = info.ImportedAt.UTC().Format(time.RFC3339)
	}
	return view
}
