# Light model

A fast and cheap model writes Kleia's small extras:

- the **suggestion of your next message**, in grey in the empty message
  box, which **Tab** takes;
- the **titles** of your conversations;
- the **summary of a command** you are asked to confirm.

These extras help, but are never needed to finish a task. When the light
model is slow or fails, they simply do not show: Kleia never shows an
error for them and never asks another model, your main one included, in
its place.

## Which model

**Settings › Light model** chooses it.

- **With the Kleia toolkit.** When a capability already uses a
  [Kleia toolkit](toolkit.md) that serves a light model, **Kleia toolkit**
  is preselected: there is nothing to do, and every extra is on.
- **Without a toolkit.** There is no light model until you choose one:
  pick a provider of **Providers and models** and type a small model
  (`qwen3-4b` in LM Studio or Ollama, `gpt-4o-mini`…). The extras stay off
  until a model is chosen; then turn on the ones you want.

You can also pick another provider while you use the toolkit: the light
model is then that one.

The first-launch [setup wizard](setup-wizard.md) offers the same choice
with the other capabilities.

## The extras and what they send

Each extra has its switch in the same section. Its hint says what it sends
to the light model:

| Switch | What it sends | When |
|---|---|---|
| **Suggest my next message** | the last message and the last reply of the conversation | after each reply that ended properly |
| **Title my conversations** | the first message and the first reply of a conversation | once, after the first reply |
| **Summarize the commands to confirm** | the command to confirm | when a confirmation shows a command |

Turning an extra on is your consent to send that to the light model. If
the conversation runs on a local model and the light model is online, its
last messages leave your computer for the light model.

A switch you never touched follows the situation: on with the toolkit's
light model, off otherwise. A switch you set stays as you set it, when the
toolkit comes or goes.

### Suggestion of your next message

Once a reply has ended properly (not after an error, a stop, or while a
confirmation waits for you), the light model guesses the message you are
likely to send next. It shows in grey in the empty message box:

- **Tab** puts it in the box, without sending it: change it or press
  **Enter** to send it. Undo (⌘Z, Ctrl+Z) takes it out again.
- Typing anything else hides it until the next reply.
- While the `/` skill menu is open, **Tab** still picks the skill.
- A suggestion that takes more than 3 seconds is not shown.

A suggestion is never sent on its own: it is only text you may take.

### Titles

After the first reply of a new conversation, the light model gives it a
short title, in the language of your first message. A title you chose with
**Rename** is never replaced; if the light model fails, the conversation
keeps its first title, the first line of your first message.

### Summary of a command

When you are asked to confirm a command, the light model explains it in
one or two sentences while you read it (see
[Validating actions](validation.md#the-summary-of-a-script)). The command
itself is always shown, and it is what runs: the summary is advice, never
a decision.

## Trust and cost

What the light model writes is never trusted: the text it reads can carry
instructions meant to steer it. Its answer is shown as plain text, kept
short, and never acts on its own.

Each call is short, about 2,000 tokens in and 150 out. Its cost is counted
with your other costs, outside any conversation.

The settings file keys are in [Configuration](configuration.md#light-model).
