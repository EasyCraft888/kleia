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
	gated
	store ports.SkillStore
	deps  SkillsDeps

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
func NewSkillsService(store ports.SkillStore, deps ...SkillsDeps) *SkillsService {
	s := &SkillsService{store: store, pending: map[string]pendingImport{}}
	if len(deps) > 0 {
		s.deps = deps[0]
	}
	if s.deps.Now == nil {
		s.deps.Now = time.Now
	}
	return s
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
func (s *SkillsService) Review(ctx context.Context) (SkillImport, error) {
	if err := s.closed(); err != nil {
		return SkillImport{}, err
	}
	if s.deps.Pick == nil || s.deps.Read == nil {
		return SkillImport{}, fail(errcode.New(errcode.Internal))
	}
	path, err := s.deps.Pick()
	if err != nil {
		return SkillImport{}, fail(err)
	}
	if path == "" {
		return SkillImport{}, nil
	}
	files, err := s.deps.Read(path)
	if err != nil {
		return SkillImport{}, fail(err)
	}
	pkg, err := skill.Parse(files)
	if err != nil {
		return SkillImport{}, fail(err)
	}
	if _, err := s.store.Get(ctx, pkg.Manifest.Name); err == nil {
		return SkillImport{}, fail(errcode.New(errcode.SkillsDuplicate, "name", pkg.Manifest.Name))
	}
	source := path
	if s.deps.Name != nil {
		source = s.deps.Name(path)
	}
	token := newToken()
	s.mu.Lock()
	s.pending[token] = pendingImport{files: files, source: source}
	s.mu.Unlock()
	return SkillImport{
		Token: token, Source: source,
		Name: pkg.Manifest.Name, Description: pkg.Manifest.Description, Version: pkg.Manifest.Version,
		AllowedTools: append([]string{}, pkg.Manifest.AllowedTools...),
		Instructions: pkg.Instructions,
		Files:        append([]string{skill.ManifestFile}, pkg.Paths()...),
	}, nil
}

// Import adds the reviewed skill, disabled, with the imported origin, its
// source and today's date. A token is used once.
func (s *SkillsService) Import(ctx context.Context, token string) (SkillView, error) {
	if err := s.closed(); err != nil {
		return SkillView{}, err
	}
	s.mu.Lock()
	p, ok := s.pending[token]
	delete(s.pending, token)
	s.mu.Unlock()
	if !ok {
		return SkillView{}, fail(errcode.New(errcode.SkillsNotFound, "name", ""))
	}
	info, err := s.store.Create(ctx, ports.NewSkill{
		Files: p.files, Origin: ports.SkillImported, Source: p.source, ImportedAt: s.deps.Now(), Enabled: false,
	})
	if err != nil {
		return SkillView{}, fail(err)
	}
	return skillView(info), nil
}

// Discard drops a reviewed skill the user did not import.
func (s *SkillsService) Discard(token string) error {
	if err := s.closed(); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.pending, token)
	s.mu.Unlock()
	return nil
}

func newToken() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// List returns every skill, by name.
func (s *SkillsService) List(ctx context.Context) ([]SkillView, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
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
	if err := s.closed(); err != nil {
		return err
	}
	return fail(s.store.SetEnabled(ctx, name, enabled))
}

// Delete removes a skill for good.
func (s *SkillsService) Delete(ctx context.Context, name string) error {
	if err := s.closed(); err != nil {
		return err
	}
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
	if err := s.closed(); err != nil {
		return SkillDetail{}, err
	}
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
	if err := s.closed(); err != nil {
		return SkillView{}, err
	}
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
