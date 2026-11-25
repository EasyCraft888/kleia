# Plan: sub-agents

The agent can hand a sub-task to a sub-agent. A sub-agent has its own
context, a subset of the agent's tools and a model of its choice. It works
in the background while the agent goes on, and its final answer comes back
through a wait. This is epic
[E37](https://github.com/EasyCraft888/kleia/issues/396), which replaces
E13-21. The decisions are [ADR 0057](../adr/0057-sub-agents.md), for the
usage [ADR 0058](../adr/0058-tool-model-usage.md), for the background
sub-agents [ADR 0059](../adr/0059-background-sub-agents.md), and for the
running sub-agents in the interface
[ADR 0060](../adr/0060-running-sub-agents-in-the-interface.md).

## Security

These rules win over every later section.

1. A sub-agent never escapes the security core. Each of its calls goes
   through the same registry, `Command`, policy, approvals and journal as
   the agent's, on the user's conversation. Its chain is the parent's chain
   followed by `subagent:<name>`.
2. Taint flows both ways. A sub-agent starts with the conversation's taint
   at the time of the delegation, and a sub-agent that sees untrusted
   content taints the conversation through the wait that reads its answer.
3. A sub-agent never gets `core.delegate`, `core.subagent_wait` nor
   `core.subagent_stop` (depth is one), `core.ask_user` (it works on its
   own) nor `memory.save` (what outlives the conversation is saved by the
   agent). It only gets tools the agent has.
4. A conversation on a local model only delegates to local models.

## Tickets

| Ticket | Scope | State |
| --- | --- | --- |
| [E37-1](https://github.com/EasyCraft888/kleia/issues/397) | The `core.delegate` tool | Built |
| [E37-2](https://github.com/EasyCraft888/kleia/issues/398) | Sub-agent usage on the parent conversation's ledger and budget | Built |
| [E37-3](https://github.com/EasyCraft888/kleia/issues/399) | Background sub-agents under a limit, wait and stop tools, call ids on confirmations | Built |
| [E37-4](https://github.com/EasyCraft888/kleia/issues/400) | Running sub-agents on their delegate block, cancelling one | Built |

## E37-1: the delegate tool (built)

- `internal/modules/subagent` holds the tool. `subagent.New(tools, models,
  usage)` takes the registry, read on each call, the offered models
  (`Available`, `Discover`, `LLM`, satisfied by the provider catalogue)
  and the cost tracker (E37-2).
  `subagent.Defaults()` makes it Automatic. `cmd/assistant` registers it in
  the same registry it reads.
- An unexported `scoped` wrapper of `agent.Tools` offers only the delegated
  subset, refuses any other tool as unknown, and rewrites the invocation:
  the parent's conversation, the parent's chain plus
  `ports.CallerSubagent`, and the taint of the parent or of the sub-agent.
  It remembers whether a result was untrusted.
- The sub-agent is an `agent.Agent` with the fixed `subagent.System` prompt,
  `MaxTurns` 10, and an in-memory conversation with the parent's id and
  taint. It has no hub, summariser or skill index. The tool's timeout is
  `subagent.Timeout`, 10 minutes.
- The model is the conversation's (`session.ModelFrom`, set by
  `session.Manager`) unless the call names an offered one. Local to remote
  is refused. Every argument is checked in `Prepare`, before any approval,
  and again in `Run`; the model is discovered before it is called.
- The sub-agent's scratchpad is an in-memory store passed through
  `ports.WithScratchpadStore`, dropped when the call returns.
- The frontend renders the chain link `subagent:<name>` through the locale
  key `validation.subagent`.

## E37-2: usage on the parent conversation (built)

[ADR 0058](../adr/0058-tool-model-usage.md).

- After the sub-agent's loop returns, whatever the outcome, the tool prices
  each of its model calls on the sub-agent's model and records it on the
  parent conversation through `session.Usage` (the cost tracker), on a
  context that is no longer cancelled. A record failure is the warning
  `subagent.usage_not_recorded` on success, joined to the error on failure.
- The priced calls travel in `command.Output.Usage`, kept by the `Command`
  even when the handler fails, into `ports.ToolResultPart.Usage`, saved
  with the conversation (`usage` in the SQLite parts JSON, no migration).
- The chat transcript adds them to the answer's usage line after the call
  that delegated, tagged with the delegate call id (`callId`, `provider`,
  `model`). The detail labels them with `chat.usage.subagentCall`, the name
  read from the delegate call's arguments.
- The header total, the costs screen and the budget read the ledger, so
  they count the sub-agents. A budget reached sends its alert and does not
  stop the sub-agent.
- Known gap: a delegation timed out or cancelled before the tool returns is
  on the ledger but not on the line.

## E37-3: background sub-agents (built)

[ADR 0059](../adr/0059-background-sub-agents.md). Supersedes, for the
delegation, the blocking call of E37-1 and the transport of E37-2.

- `subagent.New(tools, models, usage, sink, maxParallel)` gives three
  handlers over one registry (`map[conversation]map[name]*running` under a
  mutex): `core.delegate` returns at once (`sub-agent <name> started`, data
  `{"name","state":"running"}`); `core.subagent_wait {names?}` blocks until
  the named sub-agents, by default those not read yet, ended, and returns
  one section each, `<name> (done|failed: <code>|stopped: <code>)` then the
  answer, marked external when one saw untrusted content;
  `core.subagent_stop {name}` stops one and returns once it ended
  (`stopped`, or `already ended: <state>`). `Handler.Cancel(conv, callID)` is
  the user's cancel (E37-4). `cmd/assistant` passes `desktop.AgentSink()` and the setting.
- The sub-agent runs in the scope of the message (`ports.TurnScope`, set by
  `session.Manager`), with its own lifetime of `subagent.Timeout`. Once it
  ended it records its usage, emits `agent.SubAgentEnded`, stays readable
  by the wait until the message ends, then returns a `ports.LateResult`
  (its usage and `{"name","state","code"}`) that the session writes on the
  delegate call's result before the save. A sub-agent still working when
  the message ends is stopped with `subagent.stopped_answer_ended`.
- At most `subagents.max_parallel` (1 to 8, 3 by default, Settings ›
  Sub-agents) work at once in a conversation; over it the delegation is
  refused with `subagent.limit_reached`, in `Prepare` and again atomically
  in `Run`. A name stays taken until the message ends, unless its
  sub-agent ended and a wait read it.
- `command.Invocation.CallID` (the model's call; the delegate call's for a
  sub-agent's inner calls) reaches `ports.ApprovalRequest.CallID` and the
  `callId` of the interface's validation, so the chat attaches each
  confirmation to its delegate block. The block stays running until
  `subagent_ended`; a reopened one reads its state from the late data. A
  wait is a plain line, `waiting for <names>`.

## E37-4: running sub-agents in the interface (built)

[ADR 0060](../adr/0060-running-sub-agents-in-the-interface.md). There is no
separate list: the delegate block is where the user follows and cancels a
sub-agent.

- The `scoped` tools emit `agent.SubAgentStep{CallID, Name, Tool}` through
  the module's sink: the tool before each inner call, `Tool` "" once it
  returned, never its arguments nor its result. The wire kind is
  `subagent_step`, `step {callId, name, tool?}`; steps are never saved.
- The delegate call's data names the resolved model (`"model":
  "provider/model"`), at the start and in the late data.
- `Handler.Cancel(conv, callID) bool` stops one sub-agent with
  `subagent.cancelled_by_user` (the registry keeps the first stop code), so
  the next wait reports `stopped: subagent.cancelled_by_user`; false for an
  unknown call or a sub-agent already ended. The chat reaches it through
  `wails.ChatService.CancelSubAgent(conversation, callID)` and the
  `SubAgents` interface (`wails.WithSubAgents`).
- While its sub-agent works, the delegate block shows its name, model, step
  ("Thinking" between calls, "Awaiting your confirmation" while one is
  pending, else the raw tool name) and Cancel (aria "Cancel sub-agent
  {name}"); a cancelled one reads "Cancelled by you".

## Out of scope

- A sub-agent delegating to another sub-agent.
- Sub-agents that outlive the user's message, an automatic wait at the end
  of the answer, and a queue at the limit.
- A library of named sub-agent profiles, and a configurable turn limit or
  lifetime.
- A separate list of sub-agents, a history of a sub-agent's steps, nested
  blocks for its inner calls, and undoing a cancel.
