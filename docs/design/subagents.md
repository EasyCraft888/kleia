# Plan: sub-agents

The agent can hand a sub-task to a sub-agent. A sub-agent has its own
context, a subset of the agent's tools and a model of its choice, and its
final answer comes back as a tool result. This is epic
[E37](https://github.com/EasyCraft888/kleia/issues/396), which replaces
E13-21. The decisions are [ADR 0053](../adr/0053-sub-agents.md) and, for
the usage, [ADR 0054](../adr/0054-tool-model-usage.md).

## Security

These rules win over every later section.

1. A sub-agent never escapes the security core. Each of its calls goes
   through the same registry, `Command`, policy, approvals and journal as
   the agent's, on the user's conversation. Its chain is the parent's chain
   followed by `subagent:<name>`.
2. Taint flows both ways. A sub-agent starts with the conversation's taint,
   and a sub-agent that sees untrusted content taints the conversation
   through its result.
3. A sub-agent never gets `core.delegate` (depth is one) nor
   `core.ask_user`. It only gets tools the agent has.
4. A conversation on a local model only delegates to local models.

## Tickets

| Ticket | Scope | State |
| --- | --- | --- |
| [E37-1](https://github.com/EasyCraft888/kleia/issues/397) | The `core.delegate` tool | Built |
| [E37-2](https://github.com/EasyCraft888/kleia/issues/398) | Sub-agent usage on the parent conversation's ledger and budget | Built |
| [E37-3](https://github.com/EasyCraft888/kleia/issues/399) | Parallel sub-agents under a concurrency limit, call ids on events | Planned |
| [E37-4](https://github.com/EasyCraft888/kleia/issues/400) | Running sub-agents in the interface, cancelling one | Planned |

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

[ADR 0054](../adr/0054-tool-model-usage.md).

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

## E37-3: parallel sub-agents (planned)

Several `core.delegate` calls of one turn run in parallel, under a
concurrency limit. Tool events carry call ids, so the chat can tie a
sub-agent's approval to its thread call.

## E37-4: running sub-agents in the interface (planned)

The interface lists the running sub-agents and cancels one without
stopping the others or the user's request.

## Out of scope

- A sub-agent delegating to another sub-agent.
- Sub-agents that outlive the parent turn or run in the background.
- A library of named sub-agent profiles, and configurable limits.
