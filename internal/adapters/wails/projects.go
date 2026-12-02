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

func projectView(project ports.Project) ProjectView {
	folders := project.Folders
	if folders == nil {
		folders = []string{}
	}
	return ProjectView{
		ID: string(project.ID), Name: project.Name, Archived: project.Archived, Scope: project.Scope, Folders: folders,
		Instructions: project.Instructions, Provider: project.Provider, Model: project.Model,
		CreatedAt: project.CreatedAt.Format(time.RFC3339), UpdatedAt: project.UpdatedAt.Format(time.RFC3339),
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
	projects      *projectsvc.Service
	conversations ports.ConversationStore
	notify        func(event string)
	now           func() time.Time
	folders       projectFolders         // E30-5, projects_folders.go
	permissions   ProjectPermissionsDeps // E30-3
}

// NewProjectService creates the service over the projects and the
// conversation store the list reads (the history switch). notify emits a
// Wails event (nil: none).
func NewProjectService(projects *projectsvc.Service, conversations ports.ConversationStore, notify func(event string)) *ProjectService {
	if notify == nil {
		notify = func(string) {}
	}
	return &ProjectService{projects: projects, conversations: conversations, notify: notify, now: time.Now}
}

// changed tells the frontend the projects changed, and the conversation
// list too when conversations moved or went.
func (service *ProjectService) changed(conversations bool) {
	service.notify(ProjectsChangedEvent)
	if conversations {
		service.notify(ConversationsChangedEvent)
	}
}

// List returns every project, archived ones included, by name.
func (service *ProjectService) List(ctx context.Context) ([]ProjectView, error) {
	list, err := service.projects.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]ProjectView, 0, len(list))
	for _, project := range list {
		out = append(out, projectView(project))
	}
	return out, nil
}

// Get returns one project; project.not_found if unknown.
func (service *ProjectService) Get(ctx context.Context, id string) (ProjectView, error) {
	project, err := service.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return ProjectView{}, fail(err)
	}
	return projectView(project), nil
}

// Create creates a project: project.name_empty, project.name_too_long or
// project.name_taken {name} for a name it cannot have.
func (service *ProjectService) Create(ctx context.Context, name string) (ProjectView, error) {
	project, err := service.projects.Create(ctx, name)
	if err != nil {
		return ProjectView{}, fail(err)
	}
	service.changed(false)
	return projectView(project), nil
}

// Rename renames a project, with the checks of Create.
func (service *ProjectService) Rename(ctx context.Context, id, name string) error {
	if _, err := service.projects.Rename(ctx, ports.ProjectID(id), name); err != nil {
		return fail(err)
	}
	service.changed(false)
	return nil
}

// SetArchived archives or unarchives a project.
func (service *ProjectService) SetArchived(ctx context.Context, id string, archived bool) error {
	if _, err := service.projects.SetArchived(ctx, ports.ProjectID(id), archived); err != nil {
		return fail(err)
	}
	service.changed(false)
	return nil
}

// Delete deletes a project. mode says what to do with its conversations:
// "move_out" or "delete_conversations"; "" deletes an empty project only,
// project.not_empty otherwise.
func (service *ProjectService) Delete(ctx context.Context, id, mode string) error {
	err := service.projects.Delete(ctx, ports.ProjectID(id), projectsvc.DeleteMode(mode))
	// Some conversations may have moved or gone before a failure.
	service.changed(true)
	return fail(err)
}

// Conversations returns the conversations of a project, pinned first,
// then the most recent.
func (service *ProjectService) Conversations(ctx context.Context, id string) ([]ConversationSummary, error) {
	if _, err := service.projects.Get(ctx, ports.ProjectID(id)); err != nil {
		return nil, fail(err)
	}
	list, err := service.conversations.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	inProject := make([]ports.ConversationSummary, 0, len(list))
	for _, summary := range list {
		if summary.Project == ports.ProjectID(id) {
			inProject = append(inProject, summary)
		}
	}
	return summaries(inProject), nil
}

// CreateConversation creates a conversation in the project and makes it
// current: project.archived for an archived project, project.incognito
// while incognito keeps new conversations in memory.
func (service *ProjectService) CreateConversation(ctx context.Context, id string) (ConversationSummary, error) {
	conversation, err := service.projects.CreateConversation(ctx, ports.ProjectID(id))
	if err != nil {
		return ConversationSummary{}, fail(err)
	}
	service.changed(true)
	return summaries([]ports.ConversationSummary{{ID: conversation, Project: ports.ProjectID(id), UpdatedAt: service.now()}})[0], nil
}

// MoveConversation moves a conversation into the project, "" for out of
// any project, and returns what its own settings lost.
func (service *ProjectService) MoveConversation(ctx context.Context, conversation, projectID string) (MoveReportView, error) {
	var to *ports.ProjectID
	if projectID != "" {
		id := ports.ProjectID(projectID)
		to = &id
	}
	report, err := service.projects.Move(ctx, ports.ConversationID(conversation), to)
	if err != nil {
		return MoveReportView{}, fail(withID(err, conversation))
	}
	service.changed(true)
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

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
