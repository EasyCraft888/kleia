# 0090 – Edit and resend: the history is cut at the edited message

- Status: accepted
- Date: 2026-12-03
- Cites: [0005](0005-command-model.md), [0088](0088-artifacts.md), [0089](0089-failed-turns-and-resume.md)

## Context

To correct a message, the user had to send another one: the wrong request
and its answer stayed in the context the model reads. Epic F1, grilling
session of 2026-12-03: edit and resend restarts from the edited message and
does not undo tools.

## Decision

- `ChatService.Edit(id, index, text)` → `session.Manager.Edit` names the
  user's message by its position in the history (`ChatMessage.Index`); a
  position that is not a message the user wrote is
  `command.invalid_arguments`.
- `conversation.Rewind` cuts the history before that message in memory; the
  message is sent again through `agent.SendParts` with the new text and its
  attachments as stored, checked again like a new message's. A skill invoked
  with it is not invoked again. Only the text is edited.
- One save writes the cut and the new turn (and a failure marker if it fails,
  ADR 0089). An edited message the agent refuses saves nothing: the history
  stays as stored. One request at a time: `agent.busy`.
- A summary covering a cut message is dropped; the next turn summarises again
  when needed.
- Nothing outside the history is undone: files, emails, journal, artifacts,
  scratchpad, usage ledger. The interface says so when tool calls follow the
  message.
- Contamination never decreases: cutting the message that brought external
  content in keeps the conversation contaminated.

## Consequences

- Cut messages are deleted for good; keeping both versions is a fork (F1-7).
- The costs screen keeps the cost of cut answers; the thread shows the kept
  answers' usage only.
- The title is not derived again.
