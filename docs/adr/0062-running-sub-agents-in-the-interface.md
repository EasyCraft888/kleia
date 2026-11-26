# 0062 – Running sub-agents in the interface

- Status: accepted
- Date: 2026-11-25
- Completes: [ADR 0061](0061-background-sub-agents.md)

## Context

With [ADR 0061](0061-background-sub-agents.md), sub-agents work in the
background while the agent goes on. Their delegate block stays running until
they end, but the user sees neither what a sub-agent is doing nor on which
model, and can only stop the whole request. Epic E37 asks that the user
follow each running sub-agent and cancel one without stopping the others.

## Decision

The delegate block is where the user follows and cancels a sub-agent. There
is no separate list.

- **Steps.** The sub-agent's tools (the unexported `scoped` wrapper) tell
  each inner call: `agent.SubAgentStep{CallID, Name, Tool}` with the tool's
  name before the call, then with `Tool` "" once it returned. A tool outside
  the delegated subset is no step. A step never carries the call's arguments
  nor its result. It goes through the module's sink, as `SubAgentEnded`
  does; the sub-agent's loop still has no hub. On the wire it is the kind
  `subagent_step` with `step {callId, name, tool?}`. Steps are live only:
  they are never saved.
- **The model.** The delegate call's data names the resolved model,
  `"model": "provider/model"` (the conversation's when none was named), at
  the start and in the late data. A call saved before has none.
- **Cancel.** `subagent.Handler.Cancel(conv, callID) bool` stops the
  sub-agent of a delegate call, without waiting, with the code
  `subagent.cancelled_by_user`; it returns false for an unknown call or a
  sub-agent that already ended or is already stopping. The registry keeps
  one stop code per sub-agent, and the first one wins: a later stop by the
  assistant, or the end of the message, changes nothing. The next wait
  reports `<name> (stopped: subagent.cancelled_by_user)`; its usage is kept;
  a confirmation it was waiting for leaves the dialog, as the cancelled
  context ends the approval. The request and the other sub-agents go on.
- **The way in.** `wails.ChatService.CancelSubAgent(conversation, callID)
  bool` reaches the module through the adapter's `SubAgents` interface
  (`Cancel(conv, callID) bool`), given with `wails.WithSubAgents`; without
  it, nothing is cancelled. Like the request's Stop, the click is not
  journaled; its effects are (the inner calls, the wait).
- **The block.** While its sub-agent works, the delegate block shows its
  name, its model, its step (the tool it runs, "Thinking" between calls,
  "Awaiting your confirmation" while one is pending) and a Cancel button
  (aria "Cancel sub-agent {name}"), one click, no confirmation. A sub-agent
  the user cancelled reads "Cancelled by you". Every text comes from the
  en/fr locales.

## Consequences

- The user sees what each sub-agent does and on which model, and drops one
  whose answer is no longer needed; the Stop button still stops the request
  and every sub-agent (`subagent.stopped_answer_ended`).
- The step shows the tool's name as it is; there are no localised tool
  names in Kleia yet.
- A history of a sub-agent's steps, nested blocks for its inner calls and
  undoing a cancel would each need a new decision.
