package ports

import (
	"context"
	"errors"
	"slices"
	"time"
)

// ProjectID identifies a project: 12 random bytes in hex, never reused
// (ADR 0082).
type ProjectID string

// Project groups conversations and gives them shared settings (ADR 0082).
// Its settings are read live, at each use, by the conversations that
// belong to it: nothing of a project is copied into a conversation.
type Project struct {
	ID       ProjectID
	Name     string
	Archived bool
	// Permissions are the project's rules (E30-3): a ceiling under the
	// user's, over its conversations. Empty: the user's ceiling alone.
	Permissions []PermissionRule
	// ContaminatedGrants are the tools the project trusts even in its
	// contaminated conversations (E30-3, ADR 0079).
	ContaminatedGrants []Grant
	// Scope is the id of the search scope of its conversations (E30-4),
	// "" for the default scope.
	Scope string
	// Folders narrow the files tools of its conversations (E30-5):
	// absolute, cleaned; empty: no narrowing.
	Folders []string
	// Instructions are added to the system prompt of its conversations
	// (E30-6).
	Instructions string
	// Provider and Model are the model its new conversations start on
	// (E30-6); "" for none.
	Provider, Model      string
	CreatedAt, UpdatedAt time.Time
}

// Clone returns a copy that shares no slice with p.
func (p Project) Clone() Project {
	p.Permissions = ClonePermissions(p.Permissions)
	p.ContaminatedGrants = CloneGrants(p.ContaminatedGrants)
	p.Folders = slices.Clone(p.Folders)
	return p
}

// ErrProjectNotFound signals an unknown project.
var ErrProjectNotFound = errors.New("project not found")

// ErrProjectNotEmpty signals a project that still holds conversations.
var ErrProjectNotEmpty = errors.New("project not empty")

// ProjectStore keeps the projects, in kleia.db next to the conversations
// (ADR 0082). The link of a conversation to its project is
// ConversationSettings.Project.
type ProjectStore interface {
	// Projects returns every project, archived ones included, by name.
	Projects(ctx context.Context) ([]Project, error)
	// Project returns one project; ErrProjectNotFound if unknown.
	Project(ctx context.Context, id ProjectID) (Project, error)
	// CreateProject saves a new project.
	CreateProject(ctx context.Context, p Project) error
	// UpdateProject is one read-modify-write in a transaction: every
	// setter goes through it, so none overwrites another's field. An error
	// from change saves nothing; the project's id cannot change. It returns
	// the project saved; ErrProjectNotFound if unknown.
	UpdateProject(ctx context.Context, id ProjectID, change func(*Project) error) (Project, error)
	// DeleteProject removes a project. It refuses, with ErrProjectNotEmpty,
	// while a conversation belongs to it (checked in the same statement);
	// ErrProjectNotFound if unknown.
	DeleteProject(ctx context.Context, id ProjectID) error
	// ConversationsOf returns the conversations that belong to the
	// project, pinned first, then the most recent.
	ConversationsOf(ctx context.Context, id ProjectID) ([]ConversationID, error)
}

// ConversationProjects tells the project a conversation belongs to (ADR
// 0082): the one lookup every reader of a project's settings makes, live,
// at each use.
type ConversationProjects interface {
	// ProjectOf returns its project; found false: none (no conversation,
	// no settings, an incognito conversation, or a dangling id). An error
	// is a lookup that failed: the caller refuses rather than guess.
	ProjectOf(ctx context.Context, id ConversationID) (p Project, found bool, err error)
}

// ProjectFilter selects items (notes, tasks, memories) by the project they
// are attached to (ADR 0082 § Notes, tasks and memory): All is every item;
// otherwise exactly Project, "" for the items of no project. Inside a
// project conversation the tools use {Project: p}; outside, {All: true}.
type ProjectFilter struct {
	All     bool
	Project ProjectID
}

// AnyProject is the filter of every item.
var AnyProject = ProjectFilter{All: true}

// Admits tells whether an item attached to p is selected.
func (f ProjectFilter) Admits(p ProjectID) bool {
	return f.All || f.Project == p
}
