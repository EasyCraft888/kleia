package wails

import (
	"context"
	"time"

	projectsvc "github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ProjectsChangedEvent tells the frontend to reload the projects (a
// project created, renamed, archived, deleted, changed, or a conversation
// moved in or out).
const ProjectsChangedEvent = "projects:changed"

// ProjectView is a project as the interface shows it (ADR 0082). Its
// settings are read as stored; each is changed by its own method.
type ProjectView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
	// Scope is the id of the search scope of its conversations, "" for the
	// default one (E30-4).
	Scope string `json:"scope"`
	// Folders narrow the files tools of its conversations (E30-5).
	Folders []string `json:"folders"`
	// Instructions are added to the prompt of its conversations (E30-6).
	Instructions string `json:"instructions"`
	// Provider and Model are the model its new conversations start on,
	// "" for none (E30-6).
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// CreatedAt and UpdatedAt are RFC 3339 dates.
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func projectView(p ports.Project) ProjectView {
	folders := p.Folders
	if folders == nil {
		folders = []string{}
	}
	return ProjectView{
		ID: string(p.ID), Name: p.Name, Archived: p.Archived, Scope: p.Scope, Folders: folders,
		Instructions: p.Instructions, Provider: p.Provider, Model: p.Model,
		CreatedAt: p.CreatedAt.Format(time.RFC3339), UpdatedAt: p.UpdatedAt.Format(time.RFC3339),
	}
}

// MoveReportView is what moving a conversation dropped from its own
// settings, which the interface shows.
type MoveReportView struct {
	// DroppedRules are the patterns of its rules looser than the new
	// ceiling.
	DroppedRules []string `json:"droppedRules"`
	// DroppedGrants are the tools of its dedicated grants the new ceiling
	// forbids.
	DroppedGrants []string `json:"droppedGrants"`
	// ModelChanged: it now runs on the project's model.
	ModelChanged bool `json:"modelChanged"`
	// ModelError is the code of why it could not be switched to the
	// project's model, "" when it was or did not have to be; the move
	// stands.
	ModelError errcode.Code `json:"modelError"`
}

// ProjectService lets the user manage the projects and the conversations
// in them (ADR 0082). It is a user action only: no tool reaches it, and
// the model never reads nor changes a project. Each later ticket of E30
// adds its methods in its own file, projects_<topic>.go.
type ProjectService struct {
	projects *projectsvc.Service
	convs    ports.ConversationStore
	notify   func(event string)
	now      func() time.Time
	folders  projectFolders         // E30-5, projects_folders.go
	perms    ProjectPermissionsDeps // E30-3
}

// NewProjectService creates the service over the projects and the
// conversation store the list reads (the history switch). notify emits a
// Wails event (nil: none).
func NewProjectService(projects *projectsvc.Service, convs ports.ConversationStore, notify func(event string)) *ProjectService {
	if notify == nil {
		notify = func(string) {}
	}
	return &ProjectService{projects: projects, convs: convs, notify: notify, now: time.Now}
}

// changed tells the frontend the projects changed, and the conversation
// list too when conversations moved or went.
func (s *ProjectService) changed(conversations bool) {
	s.notify(ProjectsChangedEvent)
	if conversations {
		s.notify(ConversationsChangedEvent)
	}
}

// List returns every project, archived ones included, by name.
func (s *ProjectService) List(ctx context.Context) ([]ProjectView, error) {
	list, err := s.projects.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]ProjectView, 0, len(list))
	for _, p := range list {
		out = append(out, projectView(p))
	}
	return out, nil
}

// Get returns one project; project.not_found if unknown.
func (s *ProjectService) Get(ctx context.Context, id string) (ProjectView, error) {
	p, err := s.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return ProjectView{}, fail(err)
	}
	return projectView(p), nil
}

// Create creates a project: project.name_empty, project.name_too_long or
// project.name_taken {name} for a name it cannot have.
func (s *ProjectService) Create(ctx context.Context, name string) (ProjectView, error) {
	p, err := s.projects.Create(ctx, name)
	if err != nil {
		return ProjectView{}, fail(err)
	}
	s.changed(false)
	return projectView(p), nil
}

// Rename renames a project, with the checks of Create.
func (s *ProjectService) Rename(ctx context.Context, id, name string) error {
	if _, err := s.projects.Rename(ctx, ports.ProjectID(id), name); err != nil {
		return fail(err)
	}
	s.changed(false)
	return nil
}

// SetArchived archives or unarchives a project.
func (s *ProjectService) SetArchived(ctx context.Context, id string, archived bool) error {
	if _, err := s.projects.SetArchived(ctx, ports.ProjectID(id), archived); err != nil {
		return fail(err)
	}
	s.changed(false)
	return nil
}

// Delete deletes a project. mode says what to do with its conversations:
// "move_out" or "delete_conversations"; "" deletes an empty project only,
// project.not_empty otherwise.
func (s *ProjectService) Delete(ctx context.Context, id, mode string) error {
	err := s.projects.Delete(ctx, ports.ProjectID(id), projectsvc.DeleteMode(mode))
	// Some conversations may have moved or gone before a failure.
	s.changed(true)
	return fail(err)
}

// Conversations returns the conversations of a project, pinned first,
// then the most recent.
func (s *ProjectService) Conversations(ctx context.Context, id string) ([]ConversationSummary, error) {
	if _, err := s.projects.Get(ctx, ports.ProjectID(id)); err != nil {
		return nil, fail(err)
	}
	list, err := s.convs.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	in := make([]ports.ConversationSummary, 0, len(list))
	for _, c := range list {
		if c.Project == ports.ProjectID(id) {
			in = append(in, c)
		}
	}
	return summaries(in), nil
}

// CreateConversation creates a conversation in the project and makes it
// current: project.archived for an archived project, project.incognito
// while incognito keeps new conversations in memory.
func (s *ProjectService) CreateConversation(ctx context.Context, id string) (ConversationSummary, error) {
	conv, err := s.projects.CreateConversation(ctx, ports.ProjectID(id))
	if err != nil {
		return ConversationSummary{}, fail(err)
	}
	s.changed(true)
	return summaries([]ports.ConversationSummary{{ID: conv, Project: ports.ProjectID(id), UpdatedAt: s.now()}})[0], nil
}

// MoveConversation moves a conversation into the project, "" for out of
// any project, and returns what its own settings lost.
func (s *ProjectService) MoveConversation(ctx context.Context, conv, projectID string) (MoveReportView, error) {
	var to *ports.ProjectID
	if projectID != "" {
		id := ports.ProjectID(projectID)
		to = &id
	}
	report, err := s.projects.Move(ctx, ports.ConversationID(conv), to)
	if err != nil {
		return MoveReportView{}, fail(withID(err, conv))
	}
	s.changed(true)
	return MoveReportView{
		DroppedRules: nonNil(report.DroppedRules), DroppedGrants: nonNil(report.DroppedGrants), ModelChanged: report.ModelChanged,
		ModelError: modelError(report.ModelErr),
	}, nil
}

// modelError is the code of a failed model switch, "" for none.
func modelError(err error) errcode.Code {
	if err == nil {
		return ""
	}
	return Classify(err).Code
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
