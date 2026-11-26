# 0063 – Agent profiles

- Status: accepted
- Date: 2026-11-26
- Amends: [ADR 0059](0059-sub-agents.md) (the arguments of `core.delegate`),
  [ADR 0061](0061-background-sub-agents.md) (the three tools)

## Context

With [ADR 0059](0059-sub-agents.md) and [ADR 0061](0061-background-sub-agents.md),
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
  - The model named in the delegation wins, and stays strict (ADR 0059).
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
- **The user's agents** (E39-3). The user writes their own agents in
  Settings › Sub-agents; they join the catalog after the standard ones.
  - *Storage.* One file per agent, `<name>.md` in the `agents` folder of
    the configuration folder, in the format above; the file name is the
    agent's name. The port `ports.AgentStore` (`List`, `Create`,
    `Update(name, profile)`, which may rename, `Delete`) lists every file
    with either its profile or its `*errcode.Error`; the adapter
    `internal/adapters/agentfiles` writes atomically (a temporary file of
    the folder renamed over the agent's), folder `0700`, files `0600`. The
    configuration folder is protected from the file tools. The profile
    type is `ports.AgentProfile`, which `agentprofile.Profile` aliases.
  - *Validation on save* is the standard one, `Validate` against the tools
    the assistant has now: a typo is refused at once
    (`agent_profile.unknown_tool`), and so is a forbidden tool. A name
    already taken, a standard agent's included, is
    `agent_profile.duplicate_name {name}`; editing or deleting an agent the
    user does not have is `agent_profile.not_found {name}`. Nothing is
    written on a refusal.
  - *Validation on load* checks the format, the name (a file whose name
    differs from its front matter's is `agent_profile.invalid_name {name}`,
    the file's name) and the forbidden tools only: a tool of a module
    turned off since does not make the agent invalid, it is left out of
    the delegation as for a standard agent. A file in error is listed in
    the settings with its code, named after the file, with Edit (which
    overwrites that file) and Delete; it is never offered to the model. A
    file named as a standard agent is listed in error
    (`agent_profile.duplicate_name`) and the standard agent wins.
  - *Freshness.* `subagent.WithUserAgents(standard, store)` reads the store
    at each listing and each delegation, every file again: a file edited
    outside Kleia counts from the next message. The folder holds a handful
    of files of at most 64 KiB, read once per tool listing, so no cache is
    kept; one keyed on modification times would miss a rewrite within the
    clock's resolution.
  - *Cannot widen.* The forbidden tools are refused on save and on load,
    and the delegation still gives only the profile's tools the assistant
    has now, minus the forbidden ones: a user's agent never gets more
    than the assistant has.
  - *Switches.* A user's agent is on until turned off, by the same
    switches (`subagent.Switched` wraps the whole catalog). Renaming an
    agent moves its switch to the new name; deleting it drops its switch.

- **Drafting an agent with help** (E39-4). In the editor of a new agent,
  "Write with help" sends the user's description (at most 2,000
  characters; blank is `command.invalid_arguments`) to
  `subagent.Drafter`, wired by `cmd/assistant` behind
  `wails.WithAgentDrafter` and bound as `SettingsService.DraftSubAgent`.
  It makes one call to the default model of the settings (none:
  `model.not_configured`), with **no tool**, a fixed English system prompt
  listing the tools a sub-agent may get (the assistant's now minus the
  forbidden ones, with their descriptions) and the offered models, the
  description being the user's message. The answer must be one JSON object
  of the profile's keys (a surrounding code fence is tolerated); anything
  else is `subagent.draft_failed`. The draft is then cleaned, never
  trusted: tools the assistant lacks or a sub-agent never gets are
  dropped, a model not offered is dropped (the conversation's), the name
  is made a slug of the name pattern, the description and prompt are cut
  to their limits. It is **not validated**: the editor receives it even
  when the save would refuse it (a name taken, no tool), and the save,
  `CreateSubAgent`, checks it as any agent of the user's. Nothing is
  written by the draft.
  - *Not a Command.* Drafting is a settings action the user starts, not a
    tool the agent calls: the call has no tools, can write nothing, and
    the user's text and the model's answer are only data that end up in
    an editor the user reviews. So it does not go through the security
    core (policy, Command, journal), like the summaries of attachments the
    user asks for.
  - *Costs.* The call is recorded through `session.Usage` with no
    conversation (an empty `ConversationID`, as the cost tracker accepts):
    it counts in the costs screen and against the monthly budget. A
    failure to record it is logged; the draft is still returned.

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
- A user's agent costs one read of the agents folder per tool listing; a
  file broken by hand shows in the settings, never silently.
- Enable switches (E39-2), user agents (E39-3) and drafting one with the
  assistant (E39-4) each build on this format; letting a profile list
  another agent, or a forbidden tool, would need a new decision.
- A draft costs one model call, counted outside any conversation; the
  model's answer never reaches the disk without the user's Save.
