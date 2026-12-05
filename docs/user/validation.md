# Validating actions

Every Kleia tool (reading a file, sending an email, deleting a task…) has a
validation level. **Only you** decide it; neither the model nor a tool can
change it.

## The three levels

| Level | What happens |
| --- | --- |
| Automatic | The action runs without asking you. |
| Ask | Kleia stops and shows you the action before running it. |
| Forbidden | The tool is not even offered to the model. |

Modules ship with cautious settings. A tool of an MCP server is always "Ask"
until you change something.

## Defaults of the built-in tools

- `core.delegate` hands a task to a sub-agent: it runs automatically, and
  each action of the sub-agent follows its own level (see
  [Sub-agents](sub-agents.md)). `core.subagent_wait` (reading the
  sub-agents' answers) and `core.subagent_stop` (stopping one) run
  automatically too.
- `scratchpad.write` and `scratchpad.read` only touch the conversation's own
  scratchpad: they run automatically, even in a conversation with external
  content. In such a conversation, what the scratchpad returns counts as
  external content.
- `help.list`, `help.read` and `help.search` only read this guide, which is
  part of the application: they run automatically and never count as
  external content.
- `email.list`, `email.search` and `email.read` only read your mail and never
  mark a message as read: they run automatically, even in a conversation
  with external content. What they return is external content: the
  conversation is then treated as such.
- A rule of yours always wins: `email.read` set to "Ask" asks before every
  read.
- `email.send` sends an email: it asks you by default, and nothing leaves
  before you approve. Each approval covers **one email only**: "For this
  session" is never offered, and the next email asks again. In a conversation
  with external content it asks even if you set it to "Automatic".
- The window shows the address the email leaves from. A reply always leaves
  from the account the original was received on. For a new email with
  several accounts, the assistant must name one; with a single account, it
  is filled in for you.
- Once sent, a copy of the email is saved in your Sent folder, with its Bcc
  recipients. If that copy fails, the email is still sent and the assistant
  tells you why (see [Copy of sent emails](configuration.md#copy-of-sent-emails)).
- An email can carry attachments: files of the folders you allowed to
  Kleia's files tools (see [Files](files.md)), 20 MiB at most once encoded,
  all files together, and 10 files at most. A file outside those folders, in
  a protected zone of the application or too large is refused before the
  window opens. The files are read when the email leaves, after your
  approval: a file changed or deleted in the meantime stops the email, and
  nothing is sent. Every kind of account sends attachments, never an email
  without them. An Outlook account sends about 1.6 MiB of files at most,
  and refuses a larger email before the window opens (see
  [Outlook](outlook.md#attachments)); Apple Mail and classic Outlook attach
  a private copy of each file, deleted afterwards (see
  [Apple Mail and classic Outlook](mail-app.md#attachments)).
- The window lists the attachments under the body, under **Attachments**:
  each file by its name, its size and its full path on your disk, checked
  to be sent. Uncheck a file to remove it from the email; check it again to
  put it back. You may remove every file; you cannot add one nor change a
  path from the window. The assistant is told which files you removed, as
  for any other change to the draft. Below the list, the number and the
  total size of the files kept; when they come close to the account's limit
  (80 %), a warning tells the limit: remove a file if the email is refused.
  A file that came from the Internet is flagged **Downloaded**; in a
  conversation with external content, a warning above the files asks you
  to check you meant to send them (see
  [External content](external-content.md#emails-with-attachments)).
  Once sent, the assistant is told the names and sizes of the files sent,
  and the journal lists them, never their content nor their path.
- `calendar.list`, `calendar.search` and `calendar.read` only read your
  calendars: they run automatically. What they return is external content
  (an invitation is written by someone else).
- `calendar.create`, `calendar.update` and `calendar.delete` change your
  calendar and may notify the attendees: they ask you every time, one
  change per approval, like `email.send`. A calendar you can only read is
  refused before the window opens.
- `contacts.list`, `contacts.search` and `contacts.read` only read your
  contacts: they run automatically. What they return is external content
  (a shared address book, or a card someone sent you, may hold anything,
  its notes first).
- `contacts.create` and `contacts.update` change your contacts: they ask
  you first, and "for this session" may be offered. Contacts you can only
  read (Contacts.app, classic Outlook, a `.vcf` file) are refused before
  the window opens.

## Approving or refusing

When an action is set to "Ask", a window describes it: the tool, its
arguments and, if a sub-agent is involved, the whole call chain (for example
"Assistant › sub-agent “research” › notes.create").

### Refusing

Refusing does not end the conversation: Kleia learns that you said no and
can suggest another way of doing it.

### Stopping

You can stop Kleia at any time, even in the middle of a series of actions.

## Setting the levels

Levels are set tool by tool (`files.delete`) or by family (`files.*`,
`email.*`). See [Configuration](configuration.md#validation-rules).

A rule can also bound what its tool touches (folders, email accounts,
recipients): an action outside these constraints asks you, or is refused.
See [Constraints](configuration.md#constraints).

A conversation can be made stricter than these levels, never looser: see
[Conversation settings](conversation.md#permissions). Its rules can narrow
your constraints (fewer folders), never widen them: an action outside your
own constraints still asks, or is refused, whatever the conversation says.

## When the assistant asks for a permission

The assistant never changes a level. When a task needs one, it may ask you
for it with the tool `permissions.request`: it names the tool, the level it
wants ("Run without asking" or "Ask before each call"), optional bounds (the
folders, the email accounts or the recipients it would touch) and its
reason. The dialog shows all of it; the reason is set apart as the
assistant's own words, not Kleia's advice.

- **Once**: only the next call of that tool, in this conversation and
  inside the bounds asked for, runs at the level asked for. A call outside
  them asks as usual and keeps the grant; the one after follows your levels
  again.
- **For this conversation**: the rule is saved in the conversation's
  settings, with its bounds: a call outside them still asks. You see it in
  the conversation's Permissions tab. Your own
  levels and the other conversations do not change.
- **Refuse**: nothing changes, and the optional note tells the assistant why.

A conversation can never be looser than your own levels: when the assistant
asks for more than they allow (a tool you set to "Ask", to run without
asking), "For this conversation" is disabled and says why; you can still
grant it once, or change your levels in the settings. Some requests are
answered without a dialog: a tool you forbid stays forbidden, an email to
send always asks, one by one, and a tool that already has the level asked
for needs nothing more. You can forbid `permissions.request` itself like any
tool.

In a conversation with external content, the request offers "Yes, this
time" and "Yes, always, even in contaminated conversations" instead (see
below): "always" saves the rule in the conversation, as "For this
conversation" does, and trusts the tool even when the conversation is
contaminated.

## The validation dialog

When an action waits for you, a dialog opens over the window:

- **the action in plain words** ("Send an email to Julien Morel", "Delete 5
  files (1.8 GB)", "Move draft.md to archive/draft.md"), then who asks for
  it: the assistant, or a sub-agent it delegated to;
- **why you are asked**: the tool is set to "Ask" in your settings, the
  action is outside the folders, accounts or recipients its rule allows, or
  the conversation contains external content;
- **what will be done**: an email draft you can edit, the list of files,
  where you uncheck those to keep, or, for other actions, a form with the
  action's details that you can correct before approving;
- **the scope**: "Once", or "For this session" to stop asking for this tool
  in this conversation. Some actions (sending an email) are always "Once".
  A conversation with external content has its own choices: see below.

Click the precise action button (for example "Approve and send") or press
⌘↵ to approve. "Refuse", the cross or Esc refuse; the optional note tells the
model why. If several actions wait, the dialog shows them one after the
other ("1 of 2 pending"). As long as you do not answer, nothing runs; if you
stop the assistant, the action is refused.

### In a conversation with external content

When the conversation contains external content, every dialog (an action to
approve, or a permission the assistant asks for) shows a warning and offers
exactly:

- **Yes, this time**: this action only;
- **Yes, always, even in contaminated conversations**: the tool then runs
  without asking, even in a conversation with external content. The dialog
  asks where to save it: **This conversation** or **My defaults (every
  conversation)**;
- **Refuse**.

This dedicated permission is apart from your levels: saying "For this
session", or setting a tool to "Automatic", in a conversation without
external content never covers one that has some. Once a conversation
receives external content, the "For this session" approvals given before no
longer apply, an action set to "Automatic" that changes something asks, and
so does a rule the assistant was granted with `permissions.request`.

A dedicated permission then answers the actions that would ask you, in
conversations with or without external content:

- one saved in your defaults covers every conversation, except one whose
  own permissions made that tool stricter than yours: its restriction wins.
  One saved in a conversation covers that conversation;
- only "Forbidden" overrides it: setting the tool to "Ask" leaves the
  dedicated permission in place; revoke it in the lists below. A tool that
  asks every time (sending an email) keeps asking: its dialog offers "Yes,
  this time" only;
- a permission bounded to folders, accounts or recipients covers only the
  actions inside them. "Always" keeps the bounds of the rules that set the
  tool's level; for an action outside them, the dialog offers "Yes, this
  time" only;
- a permission asked at "Ask before each call" keeps its usual choices
  ("Once", "For this conversation"): it never becomes "always";
- an incognito conversation never offers "My defaults": its permissions
  stay in its memory;
- a web page with script written from such a conversation always asks, in
  Kleia's own words, with "Yes, this time" only: no permission covers it
  (see [Artifacts](artifacts.md#a-page-with-script-from-a-conversation-with-external-content)).

You see them, add them and revoke them in **Settings › Permissions** and in
the conversation's **Permissions** tab, under **Even when contaminated**
(see [Conversation settings](conversation.md#permissions)). To never offer
"Yes, always" in these dialogs, see [External content](external-content.md#choosing-what-counts-as-external-content):
the dedicated permissions you set in the settings still apply.

### The summary of a script

When the action is a script or a command, the dialog shows it whole, as it
will run. While you read it, the light model writes a summary of it, in one
or two sentences, in the language of the interface: "In short: deletes every
file over 1 GB in Downloads." Only the light model writes it, never the
model of the conversation. The summary only helps you decide. A model wrote
it, so it can be wrong, and it is the script below it that runs. With no
light model, with its switch **Summarize the commands to confirm** off, or
when no summary can be written, the script is shown alone. The switch is in
**Settings › Light model** (see
[Configuration](configuration.md#light-model)); a file that still holds the
former `explain_commands` setting keeps its choice there.

A bash script (the **Bash** module, off until you enable it) also shows
its folder, its **Sandbox** and its **Network**: "Cut off" unless you
allowed it in the module's settings. Where the system has no sandbox and
you allowed scripts without one, the sandbox reads "None: the script runs
with all your rights". A script always asks, and only "Yes, this time"
covers it. A command of the GitHub CLI or pandoc shows its folder and what
it does instead. See [Programs on your computer](programs.md).

### Editing an email draft

The draft shows the address the email leaves from: it cannot be changed in
the dialog (ask the assistant to send from another account instead). The
recipients ("To", "Cc", "Bcc"), the subject and the message can be edited;
separate several addresses with a comma or a semicolon. Addresses are
checked as you type: an invalid address is pointed out under its field, and
a draft without any recipient says so; in both cases the approve button
stays disabled until you fix it.

A reply shows, above the draft, the message it answers on one read-only
line: "In reply to", its sender, its subject and the day it was sent.
Kleia looked the original up before opening the window, so the reply lands
in the recipient's existing conversation, and its subject starts with
"Re:". Neither the message it answers nor the account it leaves from can be
changed in the dialog. If the original can no longer be found (deleted in
the meantime), the reply is refused before the window opens; if it is
deleted after you approve, the reply is still sent as approved.

The email sent is the version you approved, checked again by Kleia before
anything leaves. The assistant is told you edited it, with the version that
was sent, so it does not go on from its own proposal.

### Changing the calendar

The window says in one sentence what the change does: it adds an event,
changes or deletes **only this occurrence** of a recurring event, or the
**whole series**: every occurrence, not only one. Below, it shows the
event as Kleia read it just before asking, its start and its calendar.
If the event changes in the meantime (someone moves it), the change is not
made: the assistant is told to read the event again.

### Changing a contact

The window says in one sentence what the change does and in which contacts
account: it adds a contact, or changes the contact Kleia read just before
asking, named as it was read. Below, it lists the fields the change sets.
A list given (emails, phones, addresses, websites) replaces the contact's
whole list. If the contact changes in the meantime, the change is not
made: the assistant is told to read the contact again.

## What the journal keeps

Kleia's audit journal records every action, whatever its outcome, so that
what was asked and granted can be checked afterwards. It keeps metadata
only: the tool, who asked for it, your decision and the outcome, never the
content of the action. For permissions, it also keeps:

- **each request** of the assistant: the tool (unless no tool has that
  name) and the level it asked for, your answer (granted, refused, or answered without a dialog: already
  allowed, forbidden, unknown tool, asks every time) and, when granted, its
  scope: once, this conversation, or your defaults. The reason the
  assistant gave is not kept;
- **each permission saved from a dialog**: a rule granted for this
  conversation, a one-shot grant, a "For this session" approval or a "Yes,
  always, even in contaminated conversations": the tool, the level it
  gives, where it holds, its bounds (folders, accounts, recipients) and
  whether it holds even when the conversation is contaminated;
- **each action that ran without asking because of a one-shot grant, a
  "For this session" approval or a "Yes, always, even in contaminated
  conversations"**: its decision is "granted" (rather than "approved" by
  you in a dialog), with the permission's scope, so you can tell which one
  let it run. A rule granted for this conversation is journaled once, with
  the request; it then becomes one of the conversation's rules, and the
  actions it lets run show as "automatic", like any rule's.

A bash script is the exception: the journal keeps the script itself, its
exit code and the size of its output, never the output (see
[Programs on your computer](programs.md#bash)).

In incognito, with the **Audit log** switch in effect, none of this is
recorded, like every other action (see [Incognito](incognito.md)).
