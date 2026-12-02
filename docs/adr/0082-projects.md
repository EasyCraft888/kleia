# 0082 – Projects

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-27
- Amends: [0069](0069-conversation-settings-and-policy-resolution.md) in part
  (the project in the resolution chain, the move),
  [0079](0079-permission-constraints-and-requests.md) in part (the `project`
  grant scope), [0064](0064-search-scopes.md) in part (the scope of a
  project conversation)

## Context

Epic E30 groups conversations into **projects**. A project gives its
conversations shared settings: a permission ceiling, a search scope,
instructions and a default model, working folders, attached notes, tasks
and memory, and schedules (E22). A conversation belongs to no project or
to one, and can be moved.

The pieces it builds on are in place:
[ADR 0069](0069-conversation-settings-and-policy-resolution.md) defines the
chain user defaults → project ceiling → conversation and left the project
out; [ADR 0079](0079-permission-constraints-and-requests.md) reserved the
`project` scope of grants (`ports.ScopeProject`, never offered yet);
[ADR 0064](0064-search-scopes.md) gives named scopes, chosen per
conversation since E26-8; `fsguard` bounds the files tools to the user's
allowed folders; notes are Markdown files with a front matter
(`notesfs`), tasks one Markdown file (`modules/todo`), memories a table of
`kleia.db`.

Eight tickets (E30-2 … E30-9) implement the epic, most of them in parallel
from the same base. This record fixes the entity, the storage, where each
setting is resolved, what moving does, and who owns which shared piece.

## Decision

### The project

```go
// internal/ports/project.go
type ProjectID string // 12 random bytes in hex, never reused

type Project struct {
    ID       ProjectID
    Name     string
    Archived bool
    // Permissions are the project's rules (E30-3): a ceiling under the
    // user's, over its conversations. Empty: the user's ceiling alone.
    Permissions        []PermissionRule
    ContaminatedGrants []Grant // E30-3, ADR 0079
    Scope              string  // E30-4: a scope id, "" for the default scope
    Folders            []string // E30-5: absolute, cleaned; empty: no narrowing
    Instructions       string   // E30-6
    Provider, Model    string   // E30-6: "" for none
    CreatedAt, UpdatedAt time.Time
}
```

- **Name**: trimmed, 1 to 100 runes, no line break, unique among the
  projects whatever its case (`strings.EqualFold`). Codes
  `project.name_empty`, `project.name_too_long` (a line break too),
  `project.name_taken {name}`.
- **Archived**: hidden from the sidebar's main list, listed under
  "Archived". Its conversations stay in it and keep its settings; no
  conversation can be created in it or moved into it
  (`project.archived`). Unarchiving restores it.
- An unknown id is `project.not_found` (`ports.ErrProjectNotFound`).

### Storage

The projects live in `kleia.db`, next to the conversations. **Migration 12
(`projects`) creates the whole table, every column of every ticket**, so no
other ticket of the epic touches the `projects` schema:

```sql
-- Projects (ADR 0082): settings shared by their conversations. JSON columns
-- hold PermissionRule, Grant and folder arrays.
CREATE TABLE projects (
	id                  TEXT    PRIMARY KEY,
	name                TEXT    NOT NULL,
	archived            INTEGER NOT NULL DEFAULT 0,
	permissions         TEXT    NOT NULL DEFAULT '[]',
	contaminated_grants TEXT    NOT NULL DEFAULT '[]',
	scope               TEXT    NOT NULL DEFAULT '',
	folders             TEXT    NOT NULL DEFAULT '[]',
	instructions        TEXT    NOT NULL DEFAULT '',
	provider            TEXT    NOT NULL DEFAULT '',
	model               TEXT    NOT NULL DEFAULT '',
	created_at          INTEGER NOT NULL,
	updated_at          INTEGER NOT NULL
);
-- The project a conversation belongs to, '' for none.
ALTER TABLE conversation_settings ADD COLUMN project TEXT NOT NULL DEFAULT '';
CREATE INDEX conversation_settings_project ON conversation_settings (project) WHERE project <> '';
```

Times are nanoseconds, as in the other tables. The port, prefixed because
the same store keeps the conversations:

```go
type ProjectStore interface {
    Projects(ctx) ([]Project, error)            // archived included, by name
    Project(ctx, id) (Project, error)           // ErrProjectNotFound
    CreateProject(ctx, Project) error
    // UpdateProject is one read-modify-write in a transaction: every
    // setter of every ticket goes through it, so none overwrites another's
    // field. An error from change saves nothing.
    UpdateProject(ctx, id, change func(*Project) error) (Project, error)
    // DeleteProject refuses, with ErrProjectNotEmpty, while a
    // conversation belongs to it (checked in the same statement).
    DeleteProject(ctx, id) error
    ConversationsOf(ctx, id) ([]ConversationID, error)
}
```

The adapter is `internal/adapters/sqlite/projects.go`, on the store of
`kleia.db`. There is no foreign key from `conversation_settings.project`:
`DeleteProject` checks emptiness, and an id is never reused.

### Membership

- The link is **`ConversationSettings.Project`** (column
  `conversation_settings.project`), not a field of `ports.Conversation`:
  `session.Manager` saves whole conversations in a goroutine, and a stale
  `Save` must never undo a move. Every write of a conversation's settings
  is already a read-modify-write (`ConversationSettingsUpdater`), which
  keeps `Project`; a writer that builds settings from scratch (a new
  conversation's copy, a reset) keeps the project it had.
- Only `project.Service` sets `Project`. No tool, no other Wails service.
- **An incognito conversation is never in a project**
  (`project.incognito`): creating a conversation in a project while
  incognito with `history` in effect is refused, so is moving an incognito
  conversation. Incognito leaves no trace; a project is a durable place.
  `memstore` therefore never holds a project.
- `ports.ConversationSummary` gains `Project`; the SQLite `List` and
  `Search` read it with a join. `ConversationsOf` reads the index.

### Resolution: one lookup, live, at each use

```go
// ConversationProjects tells the project a conversation belongs to.
type ConversationProjects interface {
    // ProjectOf returns its project; found false: none (no conversation,
    // no settings, an incognito conversation, or a dangling id).
    ProjectOf(ctx, ConversationID) (p Project, found bool, err error)
}
```

Implemented by `project.Resolver` (`internal/domain/project`) over
`History.Settings()` and the `ProjectStore`. A call's conversation comes
from `command.InvocationFrom(ctx)`, as `knowledge.ConversationScope` does;
sub-agents carry their parent's conversation, so they follow its project.

- **Nothing of a project is copied into a conversation**: ceiling, scope,
  folders and instructions are read at each call or message, so a change
  of the project applies at once to all its conversations. The only copies
  are the ones ADR 0069 already makes (the user's rules at creation) and
  the conversation's model.
- **A lookup error refuses**: the security core refuses the call with
  `command.project_unavailable` (journaled), the knowledge search and the
  files tools return the same code. Nobody falls back to "no project": the
  project may be stricter. Only the listing of offered tools falls back to
  the user's ceiling, as in ADR 0069 (`Execute` still refuses).

### Creating, moving, deleting

`internal/domain/project.Service` is the only write path; its `Deps` are
functions and ports (`Store`, `Settings ports.ConversationSettingsUpdater`,
`Open`, `DeleteConversation`, `Forget`, `Ceiling`, `Tools`, `IsIncognito`,
`Incognito`, `Now`, `NewID`), no adapter. `Settings` is the history itself
(`History.UpdateConversationSettings`, the same serialised
read-modify-write as `History.Settings()`); `Incognito() bool` tells
whether a new conversation would be held in memory now, which
`IsIncognito(conv)` cannot tell before the conversation exists.

- **Create in a project**: `History.OpenIn(ctx, apply func(*ports.Conversation,
  *ports.ConversationSettings) error)` creates the conversation with the
  copy of ADR 0069, passed through `apply` before it is saved; an error
  undoes it. It reuses the current empty conversation only if it already
  belongs to that project (the `Project` apply gives), and a plain `Open`
  never reuses one that belongs to a project. `apply` runs under the
  history's lock, maybe twice: it only changes its arguments. `apply` is the
  move below, from no project.
- **Move** (`Move(ctx, conv, to *ProjectID)`, nil for out of any project;
  the same project is a no-op), in one `UpdateConversationSettings`:
  1. `Project` is set;
  2. the conversation's rules looser than the **new** ceiling for a
     registered tool are dropped (`policy.Clamp(ceiling, rules, tools)
     (kept, dropped)`, the save check of ADR 0069 rule by rule);
  3. its dedicated grants on a tool the new ceiling forbids are dropped;
  4. its `Scope` is cleared (inside a project, the project's applies;
     outside, the default);
  then, outside the transaction, its session grants are forgotten
  (`Core.ForgetConversation`) and the conversation's model becomes the
  project's when it has one (E30-6). A model that cannot be switched does
  not undo the committed move: it is reported. Its own instructions,
  contamination, notes, tasks, memories and schedules are untouched. A
  running turn sees the new settings from its next call. `Move` returns
  `MoveReport{DroppedRules []string, DroppedGrants []string, ModelChanged
  bool, ModelErr error}` (patterns and tools; the view gives `ModelErr` as
  its error code), which the interface shows.
- **Rules a project edit leaves above it** are not dropped: the runtime
  clamps them (ADR 0069) and the panel marks them. Only a move drops.
- **Delete** (`Delete(ctx, id, mode)`): with conversations, `mode` is
  required (`project.not_empty` otherwise, which the interface turns into
  the question): `move_out` moves each one out as above;
  `delete_conversations` deletes each one through
  `attachment.Keeper.DeleteConversation`, the only delete path (blobs,
  schedules cancelled by its hook). Then `DeleteProject`; a conversation
  created meanwhile makes it fail with `project.not_empty`, and the user
  retries. Notes, tasks and memories keep the id: an id no project has is
  read as "no project" (below), and nothing is rewritten.

### Permissions: the project is the ceiling

**User defaults → project → conversation.** For each tool the level is the
strictest of three independent lookups, each the longest-match of ADR 0005
with its own constraints (ADR 0079) on the same targets. The reported
`Pattern` is the strictest side's; on a tie, conversation, then project,
then user.

- `policy.(*Policy).WithProject(rules []PermissionRule, grants []Grant)
  (*Policy, error)` returns a copy with a project side; `Within` keeps its
  signature and its meaning, under that copy. The built-in defaults of the
  core tools go to the project side too, as to the conversation's.
- `command.Deps.Projects ports.ConversationProjects`; `Core.policyFor`
  folds the conversation's project in before its own rules. Nil: no
  projects.
- **A project's forbidden tool stays forbidden** in every conversation of
  it, refused before any grant is looked up; a `permissions.request` for it
  is answered `forbidden` without a dialog.
- **The project's own save check**: its rules may only restrict the
  user's: `policy.CheckWithin(userPolicy, rules, tools)`,
  `settings.above_ceiling {pattern, tool}`; constraints are checked as in
  ADR 0079 (`settings.invalid_constraint`). A conversation's save check,
  its tool levels (`policy.ToolLevels`, the "default" column) and "reset to
  my defaults" (then `policy.Clamp`) use the user ∧ project ceiling.
- **Saving the project's rules** applies at once (they are read live) and
  forgets the session grants of every conversation of the project. A
  tightening of the user's defaults still forgets all (`Core.SetPolicy`).
- **Dedicated grants** (ADR 0079 § The chain): a project's grant covers
  its conversations unless the conversation's own rules made the tool
  stricter than the ceiling; it is overridden only by a forbidden level, at
  any of the three levels. The user's own grant covers a project
  conversation unless the project's or the conversation's rules made the
  tool stricter than the user's.
- **"This project"** is offered by the approval dialog and by a
  `permissions.request` in a project conversation:
  - a request **within** the user ∧ project ceiling offers "once", "this
    conversation" and "this project";
  - a request **above the project's ceiling but within the user's** offers
    "once" and "this project" only: the project is the only saved scope
    above the ceiling, and saving there raises it for all its
    conversations;
  - a request above the user's ceiling offers "once" only, as today.
  In a contaminated conversation, "yes, always, even in contaminated
  conversations" offers this conversation, this project and the user's
  defaults, under the same conditions.
- `ports.PermissionGrants` gains `GrantProjectRule(ctx, conv, rule)`;
  `GrantContaminated` accepts `ScopeProject`. Both write the project of
  `conv` through `UpdateProject` and forget its conversations' session
  grants; no project is `command.grant_unsaved`. The journal records the
  scope `project` (ADR 0079 § Journal), never the project's name. The
  history keeps no project (its grants refuse the project scope):
  `project.Grants` (`NewGrants(History.Grants(), resolver, service)`)
  wraps them and sends the project scope to `Service.GrantRule` /
  `Service.GrantContaminated`, which check the rule as the project's own
  save does.
- Granted "this project" from a permission request, the rule is saved in
  the project's rules **and** in the asking conversation's own, so the
  conversation that asked gets it whatever its own rules held; the other
  conversations of the project get it unless their own rules are stricter.
- A project without a rule for a tool leaves it to the user's rules (the
  project side of the lookup is neutral there), unlike a conversation,
  whose rules start as a copy of the user's.
- The approval dialog of a tool call offers "this project" only as a
  place for "yes, always, even in contaminated conversations" (with this
  conversation and the user's defaults); a clean call keeps "once" and
  "for this session".

### Search scope

- A project names a scope (`Project.Scope`, `""` for the default one).
  `knowledge.ConversationScope` reads the call's project first: in a
  project conversation, `scope.ForConversation(k, project.Scope)`;
  elsewhere the conversation's own choice, as today
  (`ConversationScope(knowledge, settings, projects
  ports.ConversationProjects)`, nil: no projects). A deleted scope falls
  back to the default, and the project page says so (it compares the
  project's id with `ConversationSettingsService.Scopes()`).
- `project.Service.SetScope` checks the id against `Deps.Knowledge func()
  ports.KnowledgeSettings` (nil: no scope can be named).
- A project conversation does not choose its scope:
  `ConversationSettingsService.SetScope` refuses it with
  `settings.scope_set_by_project` (checked on `ConversationSettings.Project`
  inside the read-modify-write); the conversation panel shows the
  project's, read-only: `ConversationSettingsDeps.Projects` gives `Get` the
  project, and `ConversationSettingsView` carries `scopeFromProject`, its
  `scope` and `scopeMissing` then being the project's.
- "Create a scope" on the project page calls the existing
  `KnowledgeService.CreateScope(projectName)` then `SetScope`; its sources
  are edited in Settings › Search, where every scope lives
  (`config.yaml`). An unknown id is `knowledge.scope_not_found {id}`.

### Working folders

- `Project.Folders` are saved absolute and cleaned (`~` expanded). Each
  must be inside one of the user's allowed folders
  (`project.folder_not_allowed {folder}`) and outside the protected zones
  (`project.folder_protected {folder}`); a relative path is
  `project.folder_invalid {folder}`.
- In a project conversation with folders, the roots of the files tools
  are **the project's folders that are still inside the user's allowed
  folders**, recomputed on each call: removing an allowed folder in the
  settings narrows every project at once. If none is left, no folder is
  allowed (the usual refusal); there is never a fallback to the user's
  folders. An empty list does not narrow.
- `files.Deps` gains `Roots func(ctx) ([]string, error)`, the only source
  of the allowed folders for `guard`, `Targets`, `search` and
  `isAllowedFolder` (a root itself is never moved or deleted); nil means
  `Settings().AllowedFolders`. `files.ProjectRoots(settings, projects)` is
  that function: it reads the call's conversation from
  `command.InvocationFrom(ctx)`, and a lookup error is
  `command.project_unavailable`. The user's own preview and the list of a
  conversation's files run outside any call, so they are not narrowed.
  The guard itself is unchanged: it gets narrower roots, plus the
  protected zones as always; `fsguard` gains two helpers, `Folder` (the
  save check: absolute, cleaned, `ErrRelative`, `ErrProtected`,
  `ErrOutside`, links resolved) and `Within` (the narrowing). Folder
  constraints (ADR 0079) still apply on top.
- `project.Service.SetFolders(ctx, id, folders, FolderBounds{Allowed,
  Protected})` takes the bounds from its caller: `wails.ProjectService`
  gets them, with the folder picker, through
  `wails.WithProjectFolders(s, allowed, protected, pick)`.
- The bash and CLI runners keep the user's allowed folders: a project
  bounds them through its permission rules (forbid them, or a `folders`
  constraint).

### Instructions and model

- The system prompt is: the global prompt, the skills index, the
  scratchpad recall, **the project's instructions** under
  `session.ProjectInstructionsHeading` ("The user's instructions for this
  project:"), then the conversation's under `InstructionsHeading`. Read at
  each message through `session.Deps.Projects`; blank or unreadable adds
  nothing (the prompt is not a security boundary; the core refuses the
  calls). Sub-agents and summaries get neither, as in ADR 0069. The
  project's name is never sent.
- A conversation created in a project starts on the project's model when
  it has one that is usable (`Manager.usable`), else on the default, as
  any conversation. Moving it into a project with a model the settings
  offer switches it (`Manager.SetModel`, which accepts only those);
  moving it out leaves its model. The project's
  model is checked like a conversation's model change
  (`model.not_configured` for a model the settings do not offer).
- `project.Deps.Models` is a `project.Models` (`Offered`, `Usable`,
  `Switch`), implemented by `session.NewModelSwitch(sessions)`; nil, a
  project names no model. `Switch` reports `ModelChanged` false when the
  conversation already ran on the project's model.

### Notes, tasks and memory

Each carries an optional project; **created from a project conversation,
it gets that project**. The model never sets or reads it: no tool argument,
no field in a tool's result.

| Item | Where the project is kept |
| --- | --- |
| note | front matter key `project` (owned by `notesfs`, like `id`) |
| task | comment pair `project=<id>` of its line |
| memory | column `memories.project` (migration 13) |

- `ports.ProjectFilter{All bool; Project ProjectID}`: `All` is everything;
  otherwise exactly `Project`, `""` for "no project". Inside a project
  conversation the tools use `{Project: p}`: an item of another project, or
  of none, is not found (`ErrNoteNotFound`, the task's and the memory's
  not-found), so the model cannot read or change it. Outside, `{All:
  true}`.
- The panels (Notes, Tasks, Memory) list everything with a project filter
  (all, one project, no project); the user can change an item's project
  there. "No project" includes an id no project has any more: the panels
  filter on the list they load, which carries each item's project, against
  the projects they know.
- The stores take the filter (E30-7): `NoteStore.Create(…, project)`,
  `List(ctx, filter)`, `Search(ctx, query, filter)`, `Delete(ctx, id,
  within)`, and `NoteUpdate.Project` (the move) and `NoteUpdate.Within` (a
  note it does not admit is not found, checked under the store's lock);
  `MemoryStore.SearchMemories(…, filter)`, `ListMemories(ctx, filter)`
  and `MoveMemory(ctx, id, project)` (the same text already in the
  project is kept once: the one moved replaces it); `todo.Store` takes a
  filter on `List`, `Update`, `SetDone` and `Delete`, and `SetProject`.
  `project.Items(ctx, ConversationProjects)` is the filter of a call
  (`command.project_unavailable` when the lookup fails), shared by the
  three modules and `knowledge.search`.
- The moves and the Items section go through their own Wails service,
  `wails.ProjectItemsService` (`projects_items.go`: `Items`, `MoveNote`,
  `MoveTask`, `MoveMemory`; an unknown project is `project.not_found`),
  not methods of `ProjectService`: it needs the item stores, which the
  project service does not hold. The Notes, Tasks and Memory views return
  each item's `project`; the tools never do.
- Memory: migration 13 rebuilds `memories` with `project TEXT NOT NULL
  DEFAULT ''` and `UNIQUE (project, text)` (ids kept, `memories_fts` and
  its triggers recreated, then `rebuild`): the same fact may live in two
  projects. `SaveMemory` deduplicates within its project.
- Knowledge: `ports.KnowledgeMeta.Project` and the filter field
  `KnowledgeFieldProject` (knowledge.db migration 6, `ALTER TABLE
  knowledge_chunks ADD COLUMN project TEXT NOT NULL DEFAULT ''`; a Qdrant
  payload field and index). The notes and memory feeds set it and include
  it in the fingerprint, so a change of project re-indexes the item; a
  note or memory moved by Kleia leaves the index at once (`Indexer.Deleted`
  then `Forget`, as a deletion, and the duplicate a memory move deletes
  too), so the search of its old project never finds it while the pass
  that re-indexes it waits, on an unavailable embedder say. In a
  project conversation, `knowledge.search` keeps only the notes and memory
  chunks of that project; other kinds follow the scope alone.
  Conversation chunks are not filtered by project.

### Schedules

A schedule belongs to a project **through its conversation**: an agent
schedule's conversation is in the project, and nothing is stored on the
schedule. Its job starts an ordinary turn on that conversation (E22), so
the ceiling, scope, folders and instructions in force are the project's
at run time. A conversation moved out takes its schedules with it; a
deleted one cancels them (the existing hook of
`attachment.Keeper.DeleteConversation`). The project page lists the agent
schedules of its conversations, and creating one there first creates a
conversation in the project (titled after the schedule), then the schedule
on it. Reminders have no conversation and no project. No `schedules.db`
migration.

### Only the user

- The model never reads nor changes a project: no tool lists, reads or
  writes one; a tool result never carries a project id or name; the
  `permissions.request` answer gives the scope `project`, nothing more.
- Projects change only through `wails.ProjectService` and the services
  named below, never through `config.yaml`.
- A project can only restrict the user's rules; a conversation can only
  restrict its project's. The only way above a project's ceiling is the
  user granting "this project".
- A project's folders can only narrow the user's allowed folders.

### Shared pieces and who owns them

Tickets E30-3 … E30-8 start from E30-2 and run in parallel; E30-9 and
E30-10 too. To keep them apart:

- **Migrations.** In `kleia.db` a version is a position in `migrations`.
  E30-2 owns **12**, E30-7 owns **13**; in `knowledge.db`, E30-7 owns
  **6**. No other ticket of the epic adds a migration to either. A ticket
  that finds it needs one takes the next position when it merges on the
  epic branch, after rebasing, and never renumbers a merged one.
- **Ports.** E30-2 creates `internal/ports/project.go` with the whole
  `Project` struct, `ProjectStore`, `ConversationProjects`,
  `ErrProjectNotFound`, `ErrProjectNotEmpty`. Other tickets add methods to
  the ports they own (`PermissionGrants`: E30-3; `NoteStore`,
  `MemoryStore`, `ProjectFilter`, `KnowledgeMeta.Project`: E30-7).
- **Service.** E30-2 creates `project.Service` with `Create`, `Rename`,
  `SetArchived`, `Delete`, `Move`, `CreateConversation`, and two hook
  points: `Service.ceiling(*Project) (*policy.Policy, error)` (the
  user's policy in E30-2; E30-3 folds the project in) and
  `Service.applyModel(ctx, conv, *Project) (changed bool, err error)` (a
  no-op in E30-2; E30-6 fills it). Each later setter is a new
  method in its own file (`permissions.go`, `scope.go`, `folders.go`,
  `instructions.go`), going through `UpdateProject`.
- **Wails.** E30-2 creates `wails.ProjectService` (`List`, `Get`,
  `Create`, `Rename`, `SetArchived`, `Delete(id, mode)`, `Conversations`,
  `CreateConversation`, `MoveConversation(conv, project)`, `""` for out),
  the `projects:changed` event, and `ConversationSummary.project`. Each
  later ticket adds its methods in its own file
  `internal/adapters/wails/projects_<topic>.go` (the package imports
  `internal/domain/project` as `projectsvc`: `project` is a function
  there). `ProjectView` already carries the stored `scope`, `folders`,
  `instructions`, `provider` and `model`.
- **Error codes.** Each ticket adds its codes to `internal/errcode` in a
  block commented with its ticket, and their `errors.project.*` (or the
  owning namespace's) keys in `en.json` and `fr.json`.
- **Frontend.** E30-2 creates `frontend/src/features/projects`
  (`index.ts`, `api/projects.ts`, `components/ProjectPage.tsx` and a
  section registry `components/sections.tsx`, not mounted yet) and the
  `projects` locale namespace. E30-3 … E30-8 each add one section file
  `components/sections/<Topic>Section.tsx`, one entry in the registry and
  their keys under `projects.<topic>`. E30-9 mounts the page and owns the
  sidebar, the page header and the conversation panel's project field
  (E30-4 only makes its scope picker read-only). Shared editors
  (rules, constraints, grants) live in `frontend/src/shared/permissions`;
  no feature imports another.

### Delivery by ticket

- **E30-2 — Projects and their conversations.** Ports, migration 12,
  `sqlite/projects.go`, `project.Resolver`, `project.Service`,
  `policy.Clamp`, `History.OpenIn`, `ConversationSettings.Project` (SQLite
  and `memstore` round trip), `ConversationSummary.Project`,
  `wails.ProjectService`, the frontend skeleton; codes
  `project.not_found`, `project.name_empty`, `project.name_too_long`,
  `project.name_taken`, `project.archived`, `project.incognito`,
  `project.not_empty`, `command.project_unavailable`. Wired in
  `cmd/assistant`.
- **E30-3 — Permissions as a ceiling.** `Policy.WithProject` (with
  `InProject`, `ProjectLevels`), three-side lookup and dedicated grants,
  `command.Deps.Projects`, project-aware save checks, tool levels and
  reset in `ConversationSettingsService` (`ConversationSettingsDeps.Projects`),
  `ProjectService` `Tools`/`ContaminatedGrants`/`SetPermissions`/
  `SetToolLevel`/`SetToolConstraints`/`SetContaminatedGrants`
  (`WithProjectPermissions`), `GrantProjectRule` and `ScopeProject` in
  `project.Grants` and `requestScopes`, the "this project" choice in
  `features/validation`, the Permissions section. Wires the single
  `project.NewResolver` of `cmd/assistant`.
- **E30-4 — Search scope.** `ProjectService.SetScope`, the project branch
  of `knowledge.ConversationScope`, `settings.scope_set_by_project`, the
  read-only scope in the conversation panel, the Scope section.
- **E30-5 — Working folders.** `ProjectService.SetFolders` (with
  `PickFolder`), `files.Deps.Roots` and its narrowing (`fsguard`-style
  containment, in `internal/fsguard` if a helper is needed),
  `project.folder_*` codes, the Folders section.
- **E30-6 — Instructions and model.** `ProjectService.SetInstructions`,
  `SetModel`, `session.Deps.Projects` and `ProjectInstructionsHeading`,
  `applyModel`, the model in `CreateConversation`'s `apply`, the
  Instructions and model section.
- **E30-7 — Notes, tasks and memory.** The three storages above,
  migration 13, knowledge.db migration 6, Qdrant payload,
  `ProjectFilter`, the tools' filtering through `ConversationProjects`,
  `wails.ProjectItemsService`, the panels' project filter and "move to
  project", the Items section. Builds `project.NewResolver` in
  `cmd/assistant` as `projectResolver`, right after the history.
- **E30-8 — Schedules.** Needs E22 (schedules) in its base; it is not on
  this branch yet. Project page listing and creation of agent schedules,
  an acceptance scenario showing a scheduled turn under the project's
  ceiling, scope and instructions; the Schedules section.
- **E30-9 — Interface.** Sidebar (projects, their conversations,
  archived), navigation to the page, header (rename, archive, delete with
  the move-out or delete question), Conversations section (list, new),
  conversation panel: its project and "Move to…", with the `MoveReport`.
  The shell composes it, since no feature imports another: `Sidebar` gets
  a `projects` slot (`ProjectsNav`, whose unfolded projects render the
  shell's `ConversationList` in its `flat` mode), `ConversationPanel` a
  `projectField` slot (`ConversationProject`, in its Settings tab), and
  the central area a `project` screen (`ProjectHeader` in the header,
  `ProjectPage` below, which puts the Conversations section first when
  given `onOpenConversation`, then each registered section on its own
  card). A conversation of a known project is listed only under it, not
  in "Pinned" or "Recent"; one whose project id no project has is listed
  there. The sidebar reads the membership from
  `ConversationSummary.project`: no new binding.
- **E30-10 — User guide.** `docs/user/projects.md`, its French
  translation, the `toc.json` entry.

### Out of scope

Sharing a project with other people; a conversation in several projects;
incognito conversations in a project; a project's folders bounding the
bash and CLI runners; filtering conversation chunks of the index by
project.

## Consequences

- One lookup per call adds the project to the chain; a failure refuses
  rather than guesses, as for the conversation's rules.
- Project settings are live: editing a project changes all its
  conversations at the next call, with no copy to keep in sync. Moving is
  the only moment a conversation's own settings are rewritten.
- Laying the whole `projects` table in one migration lets seven tickets
  work in parallel without colliding on schema versions; unused columns
  hold their defaults until their ticket ships.
- Items keep a dangling project id after a project is deleted; it reads as
  "no project", and ids are never reused.
- The project is the only saved scope above a conversation's ceiling, so
  raising a permission for one conversation of a project raises it for all
  of them, which the dialog says.
