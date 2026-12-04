# 0091 – Forking a conversation: a copy up to an answer

- Status: accepted
- Date: 2026-12-03
- Cites: [0005](0005-command-model.md), [0036](0036-incognito-mode.md), [0052](0052-conversation-scratchpad.md), [0069](0069-conversation-settings-and-policy-resolution.md), [0079](0079-permission-constraints-and-requests.md), [0086](0086-refocus.md), [0088](0088-artifacts.md), [0089](0089-failed-turns-and-resume.md), [0090](0090-edit-and-resend.md)

## Context

To try another direction, the user had to lose the conversation as it was
(edit and resend, ADR 0090, cuts it). Epic F1, grilling session of
2026-12-03: "Fork from here" copies the conversation up to a message. The
product owner restricted the fork point to an answer of the model.

## Decision

- `ConversationService.Fork(id, index, title)` → `History.Fork` names the
  fork point by the position of the turn in the history
  (`ChatMessage.Index`). `conversation.ForkEnd` accepts only an assistant
  turn whose last message is a final answer (text, no tool call, no failure
  marker); anything else, a user message included, is
  `command.invalid_arguments`. The interface offers the action where
  `ChatMessage.Forkable` says so. The copy therefore always ends on an
  answer and needs no resume.
- The copy is a new conversation, in the same store as its source (an
  incognito conversation held in memory forks in memory), titled by the
  interface from a locale string, opened at once. It keeps the provider, the
  model, the incognito flag and the messages up to the end of that turn; it
  is not pinned.
- It keeps the source's conversation settings as saved: permission rules,
  dedicated grants of contaminated conversations, instructions, search scope
  (projects are gone, ADR 0086). A source without settings of its own gives
  a copy without them.
- It is contaminated when the source is, whatever the fork point:
  contamination never decreases.
- "For this session" approvals are not copied: they are held per
  conversation id by the security core (ADR 0005).
- The summary is kept when it covers no message past the fork point,
  dropped otherwise; the next turn summarises again when needed. No model
  call during a fork.
- Not copied: the scratchpad, the files staged by code runs, the usage
  ledger, the journal. Shared by reference, never duplicated: attachments
  (the same blob ids, counted by the existing references) and artifacts (the
  copied tool results keep the path and id; the record stays with the
  conversation that wrote the file).
- The settings are copied after the conversation is saved; if that fails,
  the copy is deleted.

## Consequences

- Deleting the original removes its artifact records (ADR 0088): the copy's
  page cards then read an unknown origin; the files stay.
- A shared page is one file: `artifact.update` does not check which
  conversation owns the record, so changing it from the copy changes it in
  the original too (after the usual approval). Restricting that is a
  separate product decision.
- The copy's messages keep their usage; the costs screen counts only what
  the copy spends.
- Search and the knowledge index see the copied messages in both
  conversations.
