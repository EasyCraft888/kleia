# Projects

A project groups conversations that share the same settings: what the
assistant may do, where it searches, which folders it works in, extra
instructions and a model, and the notes, tasks and memories that belong to
the work. A conversation is in no project or in one, and you can move it.
Only you create and change projects; the assistant never sees them, not
even their names.

## Creating a project

The sidebar lists your projects under **Projects**. Click **New project**
(the **+** next to the title), type its name and press Enter; Esc cancels.
The project's page opens. Two projects cannot have the same name, whatever
the case.

Click a project to open its page in the main area. The arrow next to it
shows or hides its conversations in the sidebar. A conversation of a
project is listed under it only, not under the pinned or recent
conversations.

## The project page

The header shows the project's name. Its **Actions** menu (the three dots)
offers:

- **Rename**: edit the name in place, then press Enter;
- **Archive**: the project leaves the main list of the sidebar and goes
  under **Archived**, at the bottom. Its conversations stay in it and keep
  its settings, but you cannot start a conversation in it nor move one into
  it. **Unarchive** brings it back;
- **Delete**: see [Deleting a project](#deleting-a-project).

Below the header, the page shows the project's conversations, then each of
its settings on its own card.

## Conversations in a project

The **Conversations** section lists the project's conversations; click one
to open it. **New conversation** starts a conversation in the project: it
gets the project's settings at once.

The conversation panel shows the project too: in its **Settings** tab (see
[Conversation settings](conversation.md#settings)), **Project** names the
conversation's project, or **No project**. **Move to…** moves it into
another project, or **Out of the project**.

Moving a conversation:

- gives it the settings of its new project, or none outside a project;
- removes its permission rules looser than the new project allows, and the
  "always" permissions the new project forbids;
- makes it search the new project's scope, or your default one outside a
  project;
- switches it to the new project's model, if the project has one; moving
  out of a project keeps its model;
- forgets its "For this session" approvals.

Its own instructions, its files, and its notes, tasks and memories do not
change. The panel then says where the conversation went and what the move
removed, for example "Rules looser than the project allows were removed:"
followed by the rules, or "The conversation now uses the project's model."

An [incognito](incognito.md) conversation can never be in a project: a
project is a lasting place, incognito leaves no trace. While incognito
keeps the history in memory only, you cannot start a conversation in a
project, nor move an incognito conversation into one.

## Deleting a project

**Delete** asks for a confirmation. An empty project is deleted with its
settings; this cannot be undone. When the project still holds
conversations, the dialog asks what becomes of them:

- **Move them out of the project**: they stay, out of any project, as if
  you had moved each one out;
- **Delete them too**: they are deleted with the project.

Notes, tasks and memories attached to a deleted project are kept, and count
as in no project.

## Permissions

The **Permissions** section sets what the assistant may do in the
project's conversations, tool by tool, as in
[Settings › Permissions](validation.md#setting-the-levels). A project is a
**ceiling**:

- it can only be stricter than your own permissions, and its conversations
  only stricter than the project;
- a tool the project forbids stays forbidden in all its conversations;
- a tool the project leaves alone follows your own permissions;
- a change applies at once to every conversation of the project, and
  forgets their "For this session" approvals.

The section also lists the tools that run without asking in every
conversation of the project, even once it contains external content.

When the assistant asks for a permission, or asks to always run a tool in a
conversation with external content, the dialog may offer **For this
project** or **This project**: the rule is saved in the project and holds
for all its conversations. It is the only way to go above the project's
ceiling, never above your own permissions. See
[Validating actions](validation.md#when-the-assistant-asks-for-a-permission).

## Search scope

The **Search scope** section chooses where the assistant searches your
documents in the project's conversations: one of your
[search scopes](semantic-search.md#search-scopes), or **Use my default**.
**Create a scope for this project** creates a scope named after the project
and chooses it; its sources are edited in Settings › Semantic search.

A conversation of the project does not choose its own scope: its
**Sources** tab shows the project's. If the project's scope is deleted, your
default scope applies and the section says so.

In a project conversation, the search finds only the notes and memories of
that project, besides the other sources of the scope.

## Instructions and model

- **Instructions for this project**: text added to the assistant's
  instructions in every conversation of the project, before the
  conversation's own, from the next message on. Click **Save** to keep it.
- **Model of the project**: the model new conversations of the project
  start on, and the one a conversation moved into the project switches to.
  **Use the default model** leaves the usual choice. If the model is no
  longer offered, the section says so and new conversations start on the
  default model.

## Working folders

By default, the files tools reach every folder you allow in the
[configuration](configuration.md#allowed-folders). **Add a folder…** narrows
them, in the project's conversations, to the folders you list here. A
working folder must be inside one of your allowed folders, and outside
Kleia's own folders.

If you later remove an allowed folder in the settings, the working folders
inside it stop counting at once. When none is left, the files tools reach
no folder at all in the project: they never fall back to all your allowed
folders. Remove a working folder with its bin; with none, the project does
not narrow anything.

Running scripts and programs is not narrowed by working folders: bound it
through the project's permissions.

## Notes, tasks and memory

A note, a task or a memory created in a project conversation is attached to
that project. In that conversation, the assistant sees only the notes,
tasks and memories of the project: those of another project, or of none,
are out of its reach.

The **Notes, tasks and memory** section lists what is attached to the
project. To attach an item, or move it to another project, use its project
menu in the [Notes](notes.md#the-notes-panel) and
[Tasks](tasks.md#the-tasks-panel) panels and in the
[memory list](memory.md#view-and-delete-memories). These lists have a
**Project** filter: **All projects**, **No project**, or one project.
