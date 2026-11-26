# 0061 – Background sub-agents

- Status: accepted
- Date: 2026-11-25
- Supersedes in part: [ADR 0059](0059-sub-agents.md) (blocking delegation,
  the tool timeout, the outcomes mapped by the Command, the taint on the
  delegate result, "configurable limits")
- Amends in part: [ADR 0060](0060-tool-model-usage.md) (how the usage
  travels, and § Record failure: where the warning goes)

## Context

With [ADR 0059](0059-sub-agents.md), `core.delegate` blocks the agent until
its sub-agent answers. The agent runs its tools one after the other, so two
delegations of one turn run one after the other too, and the agent cannot
keep working while a sub-agent searches. Epic E37 asks for sub-agents that
work side by side, under a limit the user chooses, each confirmation tied to
the sub-agent that asks.

The agent loop runs the calls of a turn in order, and its result order is
the model's. Running tools of a turn in parallel would change that loop for
every tool. A sub-agent is the only tool that needs to outlive its call.

## Decision

Delegation is non-blocking. The agent loop is unchanged.

- **Three tools.** `core.delegate {name, task, tools, model?}` starts the
  sub-agent and returns at once: `sub-agent <name> started`, with the data
  `{"name", "state": "running"}`. `core.subagent_wait {names?}` blocks until
  the named sub-agents, by default every one not read yet, ended, and
  returns one section per sub-agent, `<name> (done)`,
  `<name> (failed: <code>)` or `<name> (stopped: <code>)`, followed by its
  answer. `core.subagent_stop {name}` stops one and returns once it ended.
  All three are core tools of `internal/modules/subagent`, `ReadOnly`,
  `Trusted`, Automatic by default, over one registry of running sub-agents.
  The name is the sub-agent's id: it stays taken until the message ends,
  unless the sub-agent ended and a wait read it.
- **The scope of the message.** `ports.TurnScope`, put in the request's
  context by `session.Manager` (`ports.WithTurnScope`), runs a function in
  the background on a context that carries the call's values and is
  cancelled when the message ends or is cancelled. Once `SendParts`
  returned, the session closes the scope: it cancels what still works,
  waits for it, then writes each `ports.LateResult{Usage, Data}` back on the
  result of the tool call that started it (`conversation.SetLateResult`),
  before pricing and saving the conversation. The busy guard covers this
  wait: no new message starts before. A closed scope refuses new work
  (`Go` returns false). Without a scope, or once it closed,
  `core.delegate` fails closed.
- **The running sub-agent.** It works on the scope's context with its own
  lifetime of `subagent.Timeout` (10 minutes); a wait may last that and 30
  seconds more, so a sub-agent that runs out of it is reported
  `stopped: tool.timeout` rather than the wait timing out. Once its loop returned, it
  prices and records its calls (ADR 0060), emits `agent.SubAgentEnded`, then
  stays readable by the wait until the message ends. Its state goes from
  `running` to `done`, `failed` (its code: `agent.turn_limit`,
  `model.failed`, `tool.failed`) or `stopped`: by the stop tool
  (`subagent.stopped`), by the end or the cancellation of the message
  (`subagent.stopped_answer_ended`), or by its lifetime (`tool.timeout`).
  One sub-agent's failure never stops another.
- **The limit.** At most `subagents.max_parallel` sub-agents work at once in
  a conversation: 1 to 8, 3 by default, in Settings › Sub-agents, read at
  each delegation. Over it, the delegation is refused with
  `subagent.limit_reached` (param `max`) in `Prepare`, before any approval,
  and again atomically when it runs. There is no queue. An out-of-range
  number in the file starts the application in safe mode.
- **Call ids.** `command.Invocation.CallID` is the model's call at the root
  of the chain: the agent sets it to the call's id, the sub-agent's tools
  set it to the delegate call's id for every inner call, a plugin keeps it.
  `ports.ApprovalRequest.CallID` carries it to the interface (`callId`), so
  a confirmation lands on its delegate block, even when two sub-agents ask
  for the same tool.
- **Taint.** A sub-agent starts from the conversation's taint at the time
  of the delegation. Its answer taints the conversation through the wait
  that reads it (`Output.External`), not through the delegate call. One
  effect comes earlier: a sub-agent's calls run on the parent's
  conversation id, so the first confirmation a tainted sub-agent asks
  revokes that conversation's "for this session" grants (the `Command`
  revokes the grants of a contaminated invocation's conversation,
  [ADR 0048](0048-configurable-contamination.md)), before the parent itself
  is tainted at the wait. The parent then asks again for what it had
  granted: this fails safe.
- **The journal.** Each tool is its own `Command` call. A sub-agent's inner
  calls are journaled with their chain; its outcome is journaled through
  the wait that reads it.
- **Events.** `agent.SubAgentEnded{CallID, Name, Status, Code, Result,
  Untrusted, Usage}` reaches the interface as `subagent_ended`. It is
  emitted by the sink given to `subagent.New`, from the sub-agent's
  goroutine: a `Sink` may now be called from several goroutines at once,
  and the events of one goroutine keep their order. It may come after the
  message's `finished`.
- **Usage (amends ADR 0060).** The sub-agent's priced calls no longer travel
  in the delegate call's `Output.Usage`: they travel in its `LateResult`,
  written on the delegate call's result before the save, and in
  `SubAgentEnded`. The pricing, the persistence and the usage line are
  unchanged.
- **Record failure (amends ADR 0060 § Record failure).** A sub-agent whose
  usage could not all be recorded no longer warns on the delegate call,
  which returned long before: the wait that returns it carries the warning
  `subagent.usage_not_recorded`, whatever the sub-agent's outcome (done,
  failed or stopped), journaled with the wait's success. The record error
  is no longer joined to a failure.
- **Memories.** A sub-agent never gets `memory.save`; it may search the
  memories. What must outlive the conversation is saved by the agent: the
  tool descriptions ask for at most one memory per conversation, and only
  if needed. This is guidance, not enforced.

## Consequences

- The agent keeps working while its sub-agents search, and two sub-agents
  work side by side; the user sees each delegate block running until its
  sub-agent ends, its confirmations on it, and its usage.
- A sub-agent still working when the answer ends is stopped and shows
  "stopped: the answer ended"; its usage is kept. The agent must wait for or
  stop its sub-agents before answering.
- The outcome of a sub-agent never waited for is not journaled, only its
  inner calls. Quitting the application in the middle of a message leaves
  its usage off the answer's line, though it is on the ledger.
- Two sub-agents may both ask for the same tool before a session approval
  exists; the second asks again.
- Following the running sub-agents and cancelling one (E37-4) is recorded
  by [ADR 0062](0062-running-sub-agents-in-the-interface.md), through
  `Handler.Cancel(conv, callID)`. Sub-agents that outlive the message, a queue at
  the limit, and a configurable turn limit or lifetime would each need a new
  decision.
