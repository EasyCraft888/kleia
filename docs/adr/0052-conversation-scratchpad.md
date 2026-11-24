# 0052 – Conversation scratchpad

- Status: accepted
- Date: 2026-11-24

## Context

On a long agentic task (sorting ten emails, a plan in several steps), the
model has nowhere to keep its working state. It writes it in the thread,
which clutters the answers, or loses it when the context gets long. The
existing places do not fit:

- a note belongs to the user, shows in their notes, and is searched;
- a file of the Files module is outside the conversation and needs allowed
  folders;
- the memory module (E9-4) is durable and shared by every conversation;
- the knowledge index (E16) is for the user's sources.

The context summariser (`summary.Summarizer`) exists but is not wired yet.
Whatever replaces older messages later must not take the working state
with it.

## Decision

Each conversation has one **scratchpad**: a single Markdown document of at
most 16 KiB, written and read by the model with two tools, `scratchpad.write`
(replace, or `append` on a new line) and `scratchpad.read`.

- **Storage.** The scratchpad is stored with its conversation, behind the
  `ports.ScratchpadStore` port. For a saved conversation that means a
  `scratchpads` table keyed by the conversation, `ON DELETE CASCADE`, with no
  full-text index. For an incognito one it is the in-memory store, so the
  history switch (ADR 0036) routes it with its conversation. It is not a
  column of `conversations`, because the save after each turn rewrites that
  row from memory. Nothing searches it: not the conversation search, the
  memory or the knowledge index. Its content still shows in the arguments
  and results of the tool calls of the thread, since they are the thread.
- **Approval.** The two tools only touch the running conversation. They are
  declared `ReadOnly` and `Trusted` in the sense of ADR 0005, which means
  nothing outside the conversation changes. Their default level is
  Automatic, and a tainted conversation does not make them ask.
- **Taint.** A scratchpad written in a tainted conversation may hold
  injected text. `scratchpad.read` in a tainted conversation raises
  `Output.External`, so the content comes back as external, as a summary of
  such a conversation does.
- **Recall.** A non-empty scratchpad is recalled at each message by one line
  added to the system prompt: its size and date, not its content. The model
  calls `scratchpad.read` when it needs the content. Since the scratchpad is
  outside the messages, a summary of the older messages leaves it intact.
- **Interface.** The tool blocks stay folded, like any other. Under the
  block, a "Save as note" action creates a note from the content through
  the notes service. The note is the user's from then on, and the
  scratchpad is unchanged.

## Consequences

- The model can keep a plan and its progress without writing them in the
  answers, and find them again after a restart or a long thread.
- The user does not edit the scratchpad. They read it in the tool blocks and
  keep it as a note if they want to.
- Wiring the summariser later needs nothing more for the scratchpad.
