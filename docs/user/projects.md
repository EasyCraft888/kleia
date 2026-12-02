# Projects

A project groups conversations that share the same permissions: what the
assistant may do. A conversation is in no project or in one, and you can
move it.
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
- forgets its "For this session" approvals.

Its own instructions, its model, its search scope and its files do not
change. The panel then says where the conversation went and what the move
removed, for example "Rules looser than the project allows were removed:"
followed by the rules.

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
