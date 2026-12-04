# Conversation settings

Each conversation has its own settings: the files it produced or received,
where the assistant searches, what the assistant may do, and which model
answers with which instructions. Only you change them; the assistant never
reads nor changes them.

## Opening the conversation panel

Click the **Conversation settings** button (the sliders icon) in the
conversation header. The panel opens in the side panel, next to the help,
the modules and the costs, and follows the conversation you open. It has
four tabs: **Files**, **Sources**, **Permissions** and **Settings**; the
panel reopens on the last tab you used.

## Files

- **Files written**: the files the assistant created or moved in this
  conversation, documents it made (presentations, spreadsheets…) included,
  the most recent first. Click one to see it in the side panel: a text
  file shows its text, an image or a PDF shows as itself, and a web page
  opens in the page viewer (see [Artifacts](artifacts.md)).
  Any other file, such as a presentation or a spreadsheet, opens at once in
  its usual application; the panel then offers **Open again** and **Show in
  folder**. Kleia never opens a file that could run a program: show it in
  its folder instead. The arrow at the top left of the side panel, **Back to
  the conversation**, returns to this tab. A file deleted or moved away
  since is marked **Missing**.
- **Attachments**: the files you attached to your messages, with their
  size.

## Sources

The search scope of this conversation: where the assistant looks when it
searches your documents, notes, past conversations and emails (see
[Semantic search](semantic-search.md)). Choose one of your scopes, or
**Use my default**. If the chosen scope is deleted later, the conversation
goes back to your default scope and the tab says so.

## Permissions

Every tool, grouped by module, with its level in this conversation:
**Automatic**, **Ask** or **Forbidden**, the built-in defaults included (see
[Validating actions](validation.md)).

- A conversation can only be **stricter** than your own permissions: the
  levels looser than yours are greyed out. Forbid `email.send` in a
  conversation that reads untrusted mail, for example.
- A tool whose level differs from your defaults shows **Your default:** and
  your level.
- **Reset to my defaults** replaces the conversation's levels by a copy of
  your current permissions.
- **Constraints** on a tool's row limits what it may touch in this
  conversation: folders (with your system's folder picker), email accounts,
  recipients of `email.send`, and whether an action outside them asks or is
  forbidden (see [Constraints](configuration.md#constraints)); only the
  kinds the tool can be bounded by are offered. Your own
  constraints are shown as **Your permissions allow only:**, and only
  folders, accounts and recipients within them are accepted: a conversation
  can narrow your constraints, never widen them. A forbidden tool, or one
  that touches no folder, account or recipient, has none.

A new conversation starts with a copy of your permissions. When you change
your permissions in Settings later:

- **tightening** a rule applies at once, in every conversation;
- **loosening** a rule applies only to new conversations, and to one you
  reset to your defaults.

The "for this session" approvals of a conversation are forgotten when you
change its permissions.

Under **Even when contaminated**, the tab lists the tools this conversation
trusts even once it contains external content (see
[Validation](validation.md#in-a-conversation-with-external-content)): pick a
tool and click **Add**, or revoke one with its bin. They come on top of
those of Settings › Permissions.

## Settings

- **Model**: the model that answers in this conversation.
- **Instructions for this conversation**: text added to the assistant's
  instructions, from your next message on. Click **Save** to keep it.

## Incognito conversations

An incognito conversation has the same tabs. Its settings stay in memory
with it and are gone when it is (see [Incognito mode](incognito.md)).
