# 0089 – Failed turns: a marker in the history, resumed where the turn stopped

- Status: accepted
- Date: 2026-12-03
- Cites: [0005](0005-command-model.md), [0061](0061-background-sub-agents.md)

## Context

A turn that failed (a model error, a cancellation, the turn limit) left only
an event: reopened, the conversation showed nothing of it, and the user typed
the message again, which ran the tools again. Epic F1, grilling session of
2026-12-03.

## Decision

- A failed turn appends a message holding one `ports.TurnFailurePart{Code,
  Params}` (role assistant), stored as the part
  `{"type":"failure","code","params"}` in `messages.parts`; no schema change.
  The kind (error, cancelled, turn limit) is derived from the code, not
  stored. The code is never human text.
- `session.Manager` appends it (never a sub-agent), from `agent.Failure(err)`,
  in the same save as the turn; a message refused before it is added gets
  none. `agent.Code` gives the loop's errors their code, and the Wails
  boundary's `Classify` delegates to it: the code shown live and the one
  saved always agree.
- `conversation.ForModel` drops the markers; `summary.Context` and the
  summary's transcript call it: no request carries a marker, for any
  provider. The fake LLM of the tests refuses a request that carries one.
- Resume (`ChatService.Resume` → `session.Manager.Resume` →
  `agent.Agent.Resume`) needs a marker as the last message, removes it in
  memory and runs the loop on the history as it stands, on the
  conversation's current model; one save writes it all, so an app that dies
  mid-retry still shows the failed turn. Completed messages and tool results
  are kept: a tool that ran is not run again. A call marked "not executed:
  turn interrupted" is not run by Kleia; the model may ask for it again,
  through the security core. Partial streamed text was never stored.
- A resume gets a fresh budget of model calls and a fresh per-message tool
  budget (audit K-25): it is a user action, like a message. "Continue" after
  the turn limit is the same resume.
- A history whose last model-visible message is an assistant message (a
  final answer, or tool calls without results) is refused
  (`agent.not_resumable`), never repaired.
- No automatic retry.

## Consequences

- Older binaries cannot read a conversation holding a marker.
- An older marker followed by a new message stays, shown, not resumable.
- F1-2 refines the codes (`model.*`, a `provider` param) in `agent.Code`
  without touching the stored shape; F1-7 (fork) and F1-9 (export) read the
  markers through `conversation.FailureOf`.
