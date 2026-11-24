# 0053 – Sub-agents

- Status: accepted
- Date: 2026-11-25

## Context

On a broad task, such as comparing five documents or searching several
sources, the agent does everything in one context. The thread grows, one
model pays for all of it, and the intermediate steps crowd out the answer.
Epic E37 lets the agent hand a sub-task to a sub-agent that has its own
context, a subset of the tools and a model of its choice.

A sub-agent must not become a way around the security core
([ADR 0005](0005-command-model.md)). Its calls must ask, be refused and be
journaled exactly like the agent's. The user must see who is asking. The
taint of a conversation ([ADR 0048](0048-configurable-contamination.md))
must not be lost in either direction.

## Decision

Delegation is a core tool, `core.delegate`, in `internal/modules/subagent`.
It is wrapped by the security core like any other tool. Its arguments are a
`name` (a slug, `^[a-z0-9][a-z0-9-]{0,31}$`), a `task`, the `tools` the
sub-agent may use, and optionally a `model` written `<provider>/<model>`.

- **The sub-agent is an ordinary agent loop.** It is an `agent.Agent` with a
  fixed system prompt and its own in-memory conversation, which starts with
  the task alone. It has no event hub, no summariser and no skill index. Its
  final text is the tool's result. The journal is the trace of its work.
- **Tools.** The sub-agent gets a subset of the agent's tools, read from the
  registry at each call. A tool the agent does not have is refused with
  `invalid_args`, and so are `core.delegate` (depth is one) and
  `core.ask_user` (a sub-agent does not question the user). A tool outside
  the subset is unknown to the sub-agent.
- **The security core.** An unexported wrapper of `agent.Tools` runs each
  call of the sub-agent through the same registry, so through the same
  `Command`, policy, approvals and journal. The call runs on the user's
  conversation, so session approvals apply. Its chain is the parent's chain
  followed by `ports.CallerSubagent` with the sub-agent's name
  (`agent > subagent:research`). A delegation outside an invocation fails
  closed.
- **Taint.** The sub-agent's conversation starts with the parent's taint. Its
  result is marked external (`Output.External`,
  [ADR 0012](0012-handler-raises-untrusted-mark.md)) when its conversation became
  tainted or any of its results was untrusted, so the parent conversation is
  tainted in turn. The tool itself is `ReadOnly` and `Trusted` with no
  source, so its default level is Automatic. Each call of the sub-agent has
  its own level.
- **Model.** Without a model, the sub-agent runs on the conversation's model,
  which `session.Manager` puts in the context of the request
  (`session.WithModel`). If it is missing, the call fails and never falls
  back to the default model. An explicit model must be among the offered
  ones, otherwise the call is refused with `invalid_args` and the note lists
  the offered ids. A conversation on a local model only delegates to local
  models. A model no longer offered counts as local. Every check happens
  in `Prepare`, before any approval and any model call, and again when the
  tool runs. The sub-agent's model is discovered before it is called.
- **Limits.** The sub-agent has its own limit of 10 model calls. The tool's
  timeout is 10 minutes, the user's confirmations included, which is longer
  than the default tool timeout. Cancelling the user's request cancels the
  sub-agent. The Command maps the outcomes: cancelled, timeout, or failed
  with the code first in the note (`agent.turn_limit`, `model.failed`). An
  empty answer is a failure.
- **Scratchpad.** A sub-agent has its own scratchpad
  ([ADR 0052](0052-conversation-scratchpad.md)), empty at the start and kept
  in memory. It is passed to the scratchpad tools through the context
  (`ports.WithScratchpadStore`) and is dropped when the call ends, whatever
  the outcome. The parent's scratchpad is untouched.

## Consequences

- The agent can keep a long sub-task out of its context and pick a cheaper
  or local model for it, with no new permission to grant.
- A confirmation asked by a sub-agent shows it in the call chain
  ("Assistant › sub-agent “research” › …").
- Until E37-2, the sub-agent's token usage is not on the conversation's
  ledger. Until E37-3, delegations run one at a time and the chat does not
  tie a sub-agent's approval to a thread call.
- Depth beyond one and configurable limits would need a new decision.
