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
- It may search your [memories](memory.md), but never saves one. When its
  answer is worth keeping beyond the conversation, the assistant saves it
  itself, at most once per conversation.

## Standard agents

Kleia ships three ready-made agents. Rather than choosing tools itself, the
assistant can start one of them by name: the sub-agent then works under that
agent's own instructions, with its tools.

| Agent | What it does | Its tools |
|---|---|---|
| `research` | Searches the web, your notes and your files, then reports its findings, each with its source. | web search and page reading, notes, knowledge search, files (reading only) |
| `review` | Reviews a document, a note or a draft and reports its errors, gaps and what to improve, most important first. It changes nothing itself. | files and notes (reading only), knowledge search, web search and page reading |
| `summary` | Sums up documents, notes, emails or pages into a short, faithful digest, with the actions and deadlines they hold. | files and notes (reading only), email search and reading, page reading |

- An agent only gets the tools of its list that you have right now: when a
  module is turned off (web search, email), its tools are left out. An
  agent with none of its tools left cannot be started.
- The model the assistant names for the delegation wins; otherwise the
  sub-agent uses the conversation's model.
- A standard agent follows every rule below, like any other sub-agent.

### Turning an agent off

Every standard agent is on until you turn it off. In **Settings ›
Sub-agents**, the **Agents** list shows each agent, marked **Standard**,
with its description and a switch. A switch is saved at once and applies
from your next message, without a restart: an agent turned off is no longer
offered to the assistant, and a delegation to it is refused. Turn it back on
the same way. The switches are kept in the configuration file (see
[Configuration](configuration.md#sub-agents)).

## Your own agents

Next to the standard agents, you can write your own. In **Settings ›
Sub-agents**, click **New agent** and fill in:

- **Name**: how the assistant starts it, in lowercase letters, digits and
  dashes, 32 characters at most (`weekly-digest`). It must not be the name
  of a standard agent or of another of your agents.
- **Description**: what it does, in one sentence; the assistant reads it to
  choose the agent.
- **Tools**: the tools it may use, among the assistant's right now. The
  tools a sub-agent never gets (delegating, waiting for or stopping a
  sub-agent, asking you a question, saving a memory) are not offered.
- **Model**: one of your models, or **The conversation's model**.
- **Instructions**: what the agent is and how it works.

**Save the agent** checks it first: a name already taken, or a tool the
assistant does not have, is refused with its reason, and nothing is saved.
Your agent then shows in the **Agents** list, marked **Yours**, on until you
turn it off, and the assistant starts it by name like a standard one, with
the tools of its list you have right now.

- **Edit** opens the agent in the editor; renaming it keeps its switch.
- **Delete** asks you to confirm, then removes the agent and its switch.

Each agent is a file of its own, `<name>.md` in the `agents` folder of the
configuration folder, readable by you alone (see
[Configuration](configuration.md#your-agents-files)). You may edit it with
any text editor: Kleia reads it again from your next message. A file Kleia
cannot read as an agent (no description, a name that differs from the file
name, a tool a sub-agent never gets) shows in the list with its reason,
with **Edit** and **Delete**, and is never offered to the assistant. A tool
of a module you turned off since does not make the agent invalid: it is
only left out, as for a standard agent. Your agent never gets more than the
assistant has.

### Write an agent with help

In the editor of a new agent, **Write with help** lets your default model
write a first draft for you. Describe in plain words the agent you want
("an agent that sums up what changed in my notes each week", 2,000
characters at most), then click **Draft**. While the model writes, the
button reads **Drafting…**. The draft then fills the editor: a name, a
description, the tools, a model and the instructions.

- The draft is only a proposal: **nothing is saved** until you click **Save
  the agent**, which checks it like any agent of yours (a name already
  taken is refused at that point). Review it and change what you like
  first.
- The model only picks among the tools a sub-agent may get and your
  models: a tool the assistant does not have, or that a sub-agent never
  gets, is left out, and so is a model you do not have (the agent then uses
  the conversation's model).
- The model is called once, with no tool: it cannot act on anything, it
  only writes the draft.
- The call counts like any other in the costs screen and the monthly
  budget, outside any conversation.
- **Cancel** closes the dialog and leaves the editor as it was. When the
  model's answer is not an agent, or no model is configured, the dialog
  says so and you can try again.

Write with help is offered for a new agent only, not when you edit one.

## Sub-agents work in the background

A sub-agent works alongside the assistant: the assistant hands it the task
and carries on at once, then waits for its answer when it needs it. It can
start several sub-agents that work side by side, for example one on the
minutes and one on the budget, and stop one whose answer it no longer
needs. One sub-agent failing never stops the others.

In the answer, each sub-agent has its block (`core.delegate`), which stays
**Running** while the sub-agent works and then shows how it ended:
**Succeeded**, **Error**, or **Stopped**. Its validations appear on its own
block, even when two sub-agents ask for the same tool. When the assistant
waits for its sub-agents, the answer shows a plain line, "Waiting for
minutes and budget".

## Following and cancelling a sub-agent

While a sub-agent works, its block shows its name, the model it runs on and
what it is doing: the tool it is running (`notes.read`), **Thinking**
between two tools, or **Awaiting your confirmation** while one of its
actions waits for you. Click **Cancel** on the block to cancel that
sub-agent alone: the block reads **Cancelled by you**, the assistant learns
it at its next wait, and your request and the other sub-agents go on. What
the sub-agent already spent is kept. A validation it was waiting for leaves
the dialog. Once a sub-agent has ended, Cancel is gone.

The **Stop** button of the conversation still stops the whole request, and
every sub-agent with it.

How many sub-agents work at the same moment in a conversation is set in
**Settings › Sub-agents**: from 1 to 8, 3 by default (see
[Configuration](configuration.md#sub-agents)). Over that number, the
assistant is told to wait for one to end first.

A conversation on a local model only delegates to local models: what stays
on your machine does not leave it through a sub-agent.

## Your rules still apply

A sub-agent has no rights of its own. Each of its actions follows your
validation levels, as the assistant's do (see [Validation](validation.md)).
When one of its actions asks you, the window names it in the call chain:
"Assistant › sub-agent “research” › notes.create". If you refuse, the
sub-agent is told and carries on without it.

Delegating (`core.delegate`), waiting for the sub-agents
(`core.subagent_wait`) and stopping one (`core.subagent_stop`) run
automatically by default. You can set them to "Ask" or "Forbidden" like any
other tool.

## Limits

- Stopping your request stops every sub-agent too.
- A sub-agent still working when the answer ends is stopped: its block
  shows "Stopped: the answer ended", and its costs are kept.
- A sub-agent makes 10 model calls at most. It then stops, and the
  assistant is told that it did not finish.
- A sub-agent may work up to 10 minutes, including the time you take to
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
email), its answer counts as external content, and the conversation is
treated as such from the moment the assistant reads that answer (see
[External content](external-content.md)). This holds
even for a source you spared in **Settings › Contamination**: Kleia cannot
tell which source the sub-agent's answer comes from.
