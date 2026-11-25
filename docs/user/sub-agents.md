# Sub-agents

For a broad task, such as comparing several notes or searching a few
sources, the assistant can hand part of the work to a **sub-agent**. A
sub-agent is a helper that works on that one task, then gives its answer
back to the assistant. Your conversation keeps the answer, not every step
that led to it.

## How a delegation works

The assistant chooses the sub-agent's name (for example `research`), writes
its task, and gives it some of its own tools, for example only reading
notes. It may also choose another of your models; otherwise the sub-agent
uses the model of the conversation.

- The sub-agent starts from the task alone. It does not see the
  conversation.
- It can only use the tools it was given, and never asks you questions.
- It cannot hand work to another sub-agent.
- Its answer comes back to the assistant, which carries on.

A conversation on a local model only delegates to local models: what stays
on your machine does not leave it through a sub-agent.

## Your rules still apply

A sub-agent has no rights of its own. Each of its actions follows your
validation levels, as the assistant's do (see [Validation](validation.md)).
When one of its actions asks you, the window names it in the call chain:
"Assistant › sub-agent “research” › notes.create". If you refuse, the
sub-agent is told and carries on without it.

Delegating itself (`core.delegate`) runs automatically by default. You can
set it to "Ask" or "Forbidden" like any other tool.

## Limits

- Stopping your request stops the sub-agent too.
- A sub-agent makes 10 model calls at most. It then stops, and the
  assistant is told that it did not finish.
- A delegation may last up to 10 minutes, including the time you take to
  answer its validations.
- A sub-agent has its own scratchpad, empty at the start. It is deleted
  when the sub-agent finishes or stops, and the conversation's scratchpad
  is left as it was.

## Costs

Each model call of a sub-agent counts on your conversation, on the
sub-agent's model, even when it does not finish. You see it in the usage
line under the answer, the conversation's total, the costs screen and the
monthly budget (see [Interface](interface.md#costs)). A budget reached
sends its alert; it does not stop the sub-agent.

## External content

A sub-agent of a conversation with external content starts with the same
restrictions. When a sub-agent reads external content (a web page, an
email), its answer counts as external content and the conversation is
treated as such (see [External content](external-content.md)). This holds
even for a source you spared in **Settings › Contamination**: Kleia cannot
tell which source the sub-agent's answer comes from.
