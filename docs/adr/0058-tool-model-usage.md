# 0058 – Usage of a tool's model calls

- Status: accepted
- Date: 2026-11-25

## Context

A sub-agent ([ADR 0057](0057-sub-agents.md)) calls a model of its own, often
another one than the conversation's. Its calls cost money. The user must
see them where they see the cost of an answer: the usage line under it, the
conversation's total in the header, the costs screen and the monthly budget.

Until now, the only model calls of a turn were the assistant's own.
`session.Manager` prices them after the turn and records them on the
ledger, and each assistant message keeps its priced usage
(`ports.Message.Usage`). A tool result carried no usage.

## Decision

The tool that calls a model prices and records each call itself, and hands
the priced calls back with its result.

- **Pricing and recording.** `subagent.New(tools, models, usage)` takes a
  `session.Usage` (the cost tracker in `cmd/assistant`; nil means not
  priced and not recorded). Right after the sub-agent's loop returns, every
  assistant message of the sub-agent with a usage is priced on the
  sub-agent's provider and model and recorded on the user's conversation,
  whatever the outcome: success, failure, turn limit or cancellation. The
  record runs on `context.WithoutCancel`. The budget sees the spending
  before the parent's next model call, so its alert fires during the
  delegation. A budget reached does not stop the sub-agent.
- **Record failure.** A delegation that succeeded but could not record its
  usage succeeds with the warning `subagent.usage_not_recorded`, journaled.
  A delegation that failed joins the record error to its own.
- **Transport.** `command.Output.Usage []ports.MessageUsage` carries the
  priced calls. The `Command` keeps this field, and only it, when the
  handler returns an error: text, data and warnings stay success-only.
  `agent.runTools` copies it into `ports.ToolResultPart.Usage`. The "not
  executed" part of an interrupted turn has none.
- **Persistence.** The SQLite adapter stores the usage of a tool result in
  the JSON of its parts (`usage`, omitted when empty). There is no
  migration: a row saved before reads back with no usage.
- **No double count.** `session.Manager` prices and records only assistant
  messages, never tool parts. The ledger receives each sub-agent call once,
  from the tool.
- **The usage line.** The chat transcript adds the usage of each tool
  result to the answer being built, after the model call that requested
  the tool, tagged with the tool call's id (`CallUsage.callId`, with
  `provider` and `model`). The assistant's own calls have no `callId`. The
  line sums every call. The detail names a sub-agent's call after its
  delegation (`chat.usage.subagentCall`), reading the sub-agent's name from
  the delegate call's arguments. The name is not stored with the usage.
- **Incognito.** The tool result stays in the in-memory store with the rest
  of the incognito conversation. The tracker records the ledger row without
  the conversation ([ADR 0036](0036-incognito-mode.md)).

## Consequences

- The answer's usage line, the header total, the costs screen and the
  budget all include the sub-agents' spending, on the sub-agent's model.
- The `Finished` event of a turn still sums the assistant's own calls only.
  Live usage during a turn is not shown.
- Known gap: a delegation that times out, or whose request is cancelled,
  before the tool returns is on the ledger but not on the answer's line.
  The `Command` returns without waiting for the handler, so its result
  carries no usage, while the handler records its calls when its loop
  ends.
- Another tool that calls a model can follow the same path: price, record,
  return `Output.Usage`.
