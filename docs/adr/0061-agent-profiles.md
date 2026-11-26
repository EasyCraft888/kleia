# 0061 – Agent profiles

- Status: accepted
- Date: 2026-11-26
- Amends: [ADR 0057](0057-sub-agents.md) (the arguments of `core.delegate`),
  [ADR 0059](0059-background-sub-agents.md) (the three tools)

## Context

With [ADR 0057](0057-sub-agents.md) and [ADR 0059](0059-background-sub-agents.md),
the assistant writes every delegation from scratch: a name, a task, the list
of tools and maybe a model. The same kinds of sub-agents come back (search
and report, review a text, sum up documents), each time with tools picked
again and no instructions of their own. Epic E39 asks for reusable agents:
Kleia ships standard ones, and later the user enables them (E39-2) and
writes their own (E39-3).

## Decision

An **agent profile** describes a reusable sub-agent. `core.delegate` starts
one by name.

- **Format.** A Markdown file with a YAML front matter, like a skill
  ([ADR 0017](0017-skills.md)):

  ```markdown
  ---
  name: research
  description: Searches the web and your notes, then reports sourced findings.
  tools: [websearch.search, websearch.fetch, notes.search, notes.read]
  model: anthropic/claude-haiku-5-5   # optional
  ---
  You are the research agent. …
  ```

  The body is the agent's system prompt. The pure domain package
  `internal/domain/agentprofile` parses it (`Parse`) into
  `Profile{Name, Description, Prompt, Tools, Model}` and checks it against
  the assistant's tools (`Validate(p, known, forbidden)`).
- **Validation.** Every refusal is an `*errcode.Error`, never text:
  `agent_profile.invalid_format` (no front matter, not YAML, an unknown key,
  a field of the wrong type, a blank tool name), `agent_profile.invalid_name
  {name}` (the slug of a sub-agent's name, `^[a-z0-9][a-z0-9-]{0,31}$`),
  `agent_profile.missing_description`, `agent_profile.missing_prompt`,
  `agent_profile.no_tools`, `agent_profile.unknown_tool {tool}`,
  `agent_profile.forbidden_tool {tool}` (the tools a sub-agent never gets:
  `core.delegate`, `core.subagent_wait`, `core.subagent_stop`,
  `core.ask_user`, `memory.save`), `agent_profile.invalid_model {model}`
  (not `<provider>/<model>`) and `agent_profile.too_long {field, max}`: the
  description is at most 200 characters, the prompt 8 000, the file 64 KiB.
- **The catalog.** `subagent.New` takes a `Catalog`
  (`Agents() []Profile`, the agents that can be started, and
  `Agent(name) (Profile, error)`, whose error carries the code of the
  reason), read at each tool listing and each delegation; nil is no
  catalog. E39-1 wires the standard
  catalog: the profiles `research`, `review` and `summary`, embedded in
  `internal/modules/subagent/agents/*.md`, parsed and checked against the
  forbidden tools at start (`subagent.Standard`). An invalid embedded
  profile is a programming error, caught by unit tests, which also check
  that every tool listed exists in the composition root's full tool set.
  Whether a tool exists now is not checked when the catalog is built: a
  disabled module drops its tools, and the agent comes back with it. E39-2
  and E39-3 only swap the catalog's implementation.
- **Delegation.** `core.delegate` takes `{name, task, agent?, tools?,
  model?}`; `tools` is required only without `agent`.
  - An `agent` outside the catalog is refused with `subagent.unknown_agent
    {agent}`, in `Prepare` and again in `Run`. `agent` and `tools` together
    are refused as invalid arguments: the profile owns its tools.
  - The sub-agent gets the profile's tools the assistant has now, never a
    forbidden one (defence in depth). With none left, the delegation is
    refused with `subagent.agent_unavailable {agent}`.
  - The model named in the delegation wins, and stays strict (ADR 0057).
    Otherwise the profile's model, when it is offered and allowed (a
    conversation on a local model only delegates to local models);
    otherwise the conversation's model. A profile's model is a preference,
    never a reason to refuse.
  - The system prompt is the sub-agents' `System` followed by the profile's
    prompt.
  - Everything else is the same as any sub-agent: the security core, the
    chain `agent > subagent:<name>`, the journal, the taint, the costs, the
    limit at once and the background run. The delegate call's data, at the
    start and in the late data, gains `"agent": "<profile name>"`.
- **What the model reads.** The delegate tool's description is read at
  every tool listing: `Core.Wrap` reads a specification once, so the
  handler is a `command.Describer`, whose `Describe()` `Command.Spec()`
  reads again at each call (the name, the schema and the effects stay
  fixed). It reads the tools offered through `registry.Offered()`, which
  reads no description. The description ends with the catalog: `Agents you can start
  with "agent", …` then one line `- <name>: <description>` per agent. An
  agent with none of its tools available now is left out, as it cannot
  start; delegating to it all the same is refused with
  `subagent.agent_unavailable`. No agent that can start, no section.

## Consequences

- The assistant starts a well-instructed sub-agent with one word, and the
  tools of a standard agent follow the modules the user enabled.
- The delegate tool's description grows by a line per agent: the catalog
  must stay small, and descriptions short (200 characters).
- A profile's tools are a ceiling, not a permission: each call still goes
  through the user's validation levels.
- The switches of E39-2 wrap the standard catalog (`subagent.Switched`,
  over the settings in force): an agent turned off is not listed, and a
  delegation to it is refused with `subagent.agent_disabled {agent}`, in
  `Prepare` and again in `Run`.
- Enable switches (E39-2), user agents (E39-3) and drafting one with the
  assistant (E39-4) each build on this format; letting a profile list
  another agent, or a forbidden tool, would need a new decision.
