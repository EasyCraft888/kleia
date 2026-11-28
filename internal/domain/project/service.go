// Package project is the projects of E30 (ADR 0082): the only write path
// of a project and of the link of a conversation to its project
// (ConversationSettings.Project), and the lookup of a conversation's
// project every reader of a project's settings makes.
package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MaxNameLength is the most runes a project name holds.
const MaxNameLength = 100

// DeleteMode says what deleting a project does with its conversations.
type DeleteMode string

const (
	// DeleteIfEmpty deletes an empty project only: one with conversations
	// is refused with project.not_empty, which the interface turns into
	// the question.
	DeleteIfEmpty DeleteMode = ""
	// DeleteMoveOut moves each conversation out of the project first.
	DeleteMoveOut DeleteMode = "move_out"
	// DeleteConversations deletes each conversation first.
	DeleteConversations DeleteMode = "delete_conversations"
)

// Opener creates a conversation whose new settings go through apply
// before they are saved (history.History.OpenIn).
type Opener func(ctx context.Context, apply func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error)

// Deps are the dependencies of a Service: ports and functions, no adapter.
type Deps struct {
	Store ports.ProjectStore
	// Settings changes a conversation's settings in one read-modify-write
	// (the history switch).
	Settings ports.ConversationSettingsUpdater
	// Open creates a conversation and makes it current.
	Open Opener
	// DeleteConversation deletes a conversation with everything it owns
	// (attachment.Keeper.DeleteConversation, its running request stopped
	// first).
	DeleteConversation func(context.Context, ports.ConversationID) error
	// Forget forgets the session approvals of a conversation
	// (command.Core.ForgetConversation). Optional.
	Forget func(ports.ConversationID)
	// Ceiling is the user's current policy, the built-in defaults
	// included.
	Ceiling func() *policy.Policy
	// Tools are the names of the registered tools, forbidden ones
	// included.
	Tools func() []string
	// IsIncognito tells a conversation held in memory (incognito with the
	// History switch). Optional: nil, none is.
	IsIncognito func(ports.ConversationID) bool
	// Incognito tells whether a new conversation would be held in memory
	// now (incognito on, History switch on). Optional: nil, never. It is
	// also called under the history's lock, from Open's apply: it must not
	// take it.
	Incognito func() bool
	// Knowledge returns the user's current search settings: the scopes a
	// project may name (E30-4). Optional: nil, none.
	Knowledge func() ports.KnowledgeSettings
	// Models are the models a project may name, and the switch of a
	// conversation's model (E30-6). Optional: nil, a project names none.
	Models Models
	Now    func() time.Time       // optional
	NewID  func() ports.ProjectID // optional
}

// MoveReport is what a move dropped from the conversation's own settings,
// which the interface shows.
type MoveReport struct {
	// DroppedRules are the patterns of the rules looser than the new
	// ceiling.
	DroppedRules []string
	// DroppedGrants are the tools of the dedicated grants the new ceiling
	// forbids.
	DroppedGrants []string
	// ModelChanged: the conversation now runs on the project's model
	// (E30-6).
	ModelChanged bool
	// ModelErr is why the conversation could not be switched to the
	// project's model; the move stands (E30-6).
	ModelErr error
}

// Service creates, changes and deletes projects and moves conversations
// between them. It is a user action only: no tool reaches it (ADR 0082).
type Service struct {
	d Deps
	// mu serialises the checks of a name's uniqueness with the writes.
	mu sync.Mutex
}

// New creates a Service.
func New(d Deps) (*Service, error) {
	if d.Store == nil || d.Settings == nil || d.Open == nil || d.DeleteConversation == nil || d.Ceiling == nil || d.Tools == nil {
		return nil, errors.New("project: store, settings, opener, deleter, ceiling and tools are required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewID == nil {
		d.NewID = newID
	}
	return &Service{d: d}, nil
}

func newID() ports.ProjectID {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return ports.ProjectID(hex.EncodeToString(b[:]))
}

// List returns every project, archived ones included, by name.
func (s *Service) List(ctx context.Context) ([]ports.Project, error) {
	list, err := s.d.Store.Projects(ctx)
	if err != nil {
		return nil, fmt.Errorf("project: %w", err)
	}
	return list, nil
}

// Get returns one project; project.not_found if unknown.
func (s *Service) Get(ctx context.Context, id ports.ProjectID) (ports.Project, error) {
	p, err := s.d.Store.Project(ctx, id)
	if err != nil {
		return ports.Project{}, coded(err)
	}
	return p, nil
}

// Conversations returns the conversations of a project, pinned first, then
// the most recent.
func (s *Service) Conversations(ctx context.Context, id ports.ProjectID) ([]ports.ConversationID, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	ids, err := s.d.Store.ConversationsOf(ctx, id)
	if err != nil {
		return nil, coded(err)
	}
	return ids, nil
}

// Create creates a project of that name, with no settings of its own.
func (s *Service) Create(ctx context.Context, name string) (ports.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, err := s.freeName(ctx, "", name)
	if err != nil {
		return ports.Project{}, err
	}
	now := s.d.Now()
	p := ports.Project{ID: s.d.NewID(), Name: name, CreatedAt: now, UpdatedAt: now}
	if err := s.d.Store.CreateProject(ctx, p); err != nil {
		return ports.Project{}, fmt.Errorf("project: %w", err)
	}
	return p, nil
}

// Rename renames a project; its conversations stay in it.
func (s *Service) Rename(ctx context.Context, id ports.ProjectID, name string) (ports.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, err := s.freeName(ctx, id, name)
	if err != nil {
		return ports.Project{}, err
	}
	return s.update(ctx, id, func(p *ports.Project) error { p.Name = name; return nil })
}

// SetArchived archives or unarchives a project. An archived project keeps
// its conversations and their settings; none is created in it nor moved
// into it.
func (s *Service) SetArchived(ctx context.Context, id ports.ProjectID, archived bool) (ports.Project, error) {
	return s.update(ctx, id, func(p *ports.Project) error { p.Archived = archived; return nil })
}

// update is UpdateProject with the project's time of change, the store's
// errors coded. Every setter of every ticket goes through it.
func (s *Service) update(ctx context.Context, id ports.ProjectID, change func(*ports.Project) error) (ports.Project, error) {
	now := s.d.Now()
	p, err := s.d.Store.UpdateProject(ctx, id, func(p *ports.Project) error {
		if err := change(p); err != nil {
			return err
		}
		p.UpdatedAt = now
		return nil
	})
	if err != nil {
		return ports.Project{}, coded(err)
	}
	return p, nil
}

// freeName checks a project name: trimmed, 1 to MaxNameLength runes on one
// line, used by no other project than id whatever its case. Called with
// s.mu held.
func (s *Service) freeName(ctx context.Context, id ports.ProjectID, name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", refuse(errcode.ProjectNameEmpty)
	case utf8.RuneCountInString(name) > MaxNameLength || strings.ContainsAny(name, "\r\n  "):
		return "", refuse(errcode.ProjectNameTooLong)
	}
	list, err := s.d.Store.Projects(ctx)
	if err != nil {
		return "", fmt.Errorf("project: %w", err)
	}
	for _, p := range list {
		if p.ID != id && strings.EqualFold(p.Name, name) {
			return "", refuse(errcode.ProjectNameTaken, "name", p.Name)
		}
	}
	return name, nil
}

// CreateConversation creates a conversation in the project and makes it
// current: it starts from the copy of the user's defaults (ADR 0069),
// moved into the project, on the project's model when it has a usable one
// (E30-6). An archived project is project.archived; while
// a new conversation would be incognito, project.incognito.
func (s *Service) CreateConversation(ctx context.Context, id ports.ProjectID) (ports.ConversationID, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if p.Archived {
		return "", refuse(errcode.ProjectArchived)
	}
	if s.d.Incognito != nil && s.d.Incognito() {
		return "", refuse(errcode.ProjectIncognito)
	}
	ceiling, err := s.ceiling(&p)
	if err != nil {
		return "", err
	}
	conv, err := s.d.Open(ctx, func(c *ports.Conversation, set *ports.ConversationSettings) error {
		// Again under the history's lock, which turning incognito on
		// takes: the mode cannot change between this check and the save.
		if s.d.Incognito != nil && s.d.Incognito() {
			return refuse(errcode.ProjectIncognito)
		}
		s.settle(set, p.ID, ceiling)
		s.startOn(c, &p)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("project: %w", err)
	}
	return conv, nil
}

// errSameProject stops a move into the project the conversation is in.
var errSameProject = errors.New("project: already there")

// Move moves a conversation into the project to, nil for out of any
// project; the same project is a no-op. It re-applies the new project's
// defaults to the conversation's own settings, in one read-modify-write:
// its rules looser than the new ceiling are dropped, its dedicated grants
// on a tool the new ceiling forbids too, and its search scope is cleared.
// Then its session approvals are forgotten and its model becomes the
// project's (E30-6).
func (s *Service) Move(ctx context.Context, conv ports.ConversationID, to *ports.ProjectID) (MoveReport, error) {
	if s.d.IsIncognito != nil && s.d.IsIncognito(conv) {
		return MoveReport{}, refuse(errcode.ProjectIncognito)
	}
	var target *ports.Project
	var want ports.ProjectID
	if to != nil {
		p, err := s.Get(ctx, *to)
		if err != nil {
			return MoveReport{}, err
		}
		if p.Archived {
			return MoveReport{}, refuse(errcode.ProjectArchived)
		}
		target, want = &p, p.ID
	}
	ceiling, err := s.ceiling(target)
	if err != nil {
		return MoveReport{}, err
	}
	var report MoveReport
	err = s.d.Settings.UpdateConversationSettings(ctx, conv, func(set *ports.ConversationSettings, _ bool) error {
		if set.Project == want {
			return errSameProject
		}
		report = s.settle(set, want, ceiling)
		return nil
	})
	if errors.Is(err, errSameProject) {
		return MoveReport{}, nil
	}
	if err != nil {
		return MoveReport{}, fmt.Errorf("project: %w", err)
	}
	// The move is committed: its old project's session approvals go now,
	// whatever happens to the model.
	if s.d.Forget != nil {
		s.d.Forget(conv)
	}
	// A model that cannot be switched does not undo the move: it is told.
	report.ModelChanged, report.ModelErr = s.applyModel(ctx, conv, target)
	return report, nil
}

// settle puts a conversation's settings in the project to ("" for none)
// under its ceiling: the move, steps 1 to 4 (ADR 0082).
func (s *Service) settle(set *ports.ConversationSettings, to ports.ProjectID, ceiling *policy.Policy) MoveReport {
	var report MoveReport
	set.Project = to
	kept, dropped := policy.Clamp(ceiling, set.Permissions, s.d.Tools())
	set.Permissions = kept
	for _, r := range dropped {
		report.DroppedRules = append(report.DroppedRules, r.Pattern)
	}
	grants := make([]ports.Grant, 0, len(set.ContaminatedGrants))
	for _, g := range set.ContaminatedGrants {
		if ceiling.Forbidden(g.Tool) {
			report.DroppedGrants = append(report.DroppedGrants, g.Tool)
			continue
		}
		grants = append(grants, g)
	}
	set.ContaminatedGrants = grants
	set.Scope = ""
	return report
}

// ceiling is the ceiling of a conversation in the project p (nil: in
// none): the user's policy, the built-in defaults included, with the
// project's rules and dedicated grants folded in (Policy.WithProject, ADR
// 0082).
func (s *Service) ceiling(p *ports.Project) (*policy.Policy, error) {
	user := s.d.Ceiling()
	if p == nil {
		return user, nil
	}
	c, err := user.WithProject(p.Permissions, p.ContaminatedGrants)
	if err != nil {
		return nil, fmt.Errorf("project: %w", errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", ""))
	}
	return c, nil
}

// Delete deletes a project. With conversations, mode says what to do with
// them: DeleteMoveOut moves each one out, DeleteConversations deletes each
// one; DeleteIfEmpty refuses with project.not_empty. A conversation that
// joins the project meanwhile makes it fail with project.not_empty too,
// and the user retries. Notes, tasks and memories keep the id, read as "no
// project" from then on.
func (s *Service) Delete(ctx context.Context, id ports.ProjectID, mode DeleteMode) error {
	convs, err := s.Conversations(ctx, id)
	if err != nil {
		return err
	}
	for _, conv := range convs {
		switch mode {
		case DeleteMoveOut:
			_, err = s.Move(ctx, conv, nil)
		case DeleteConversations:
			err = s.d.DeleteConversation(ctx, conv)
		default:
			return refuse(errcode.ProjectNotEmpty)
		}
		if err != nil {
			return fmt.Errorf("project: %w", err)
		}
	}
	if err := s.d.Store.DeleteProject(ctx, id); err != nil {
		return coded(err)
	}
	return nil
}

// refuse is the refusal of a user action, with its code.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("project: %w", errcode.New(code, params...))
}

// coded gives the store's errors of a project their code.
func coded(err error) error {
	switch {
	case errors.Is(err, ports.ErrProjectNotFound):
		return errcode.Wrap(errcode.ProjectNotFound, err)
	case errors.Is(err, ports.ErrProjectNotEmpty):
		return errcode.Wrap(errcode.ProjectNotEmpty, err)
	default:
		return fmt.Errorf("project: %w", err)
	}
}
