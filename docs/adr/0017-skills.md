# 0017 – Skills: Agent Skills folders, instructions only

- Status: accepted
- Date: 2026-11-22
- Epic: E18 – Skills

## Context

The user wants Kleia to follow routines of their own (a weekly review, a
way of drafting emails, a meeting-notes format) without the product
hard-coding them. A skill is that routine written down: instructions, and
sometimes reference material, that the assistant reads when the task calls
for it.

Kleia already has two ways of extending what the assistant can do:

- **modules** (`internal/modules`): Go code compiled into the app, whose
  tools go through the security core;
- **plugins** (ADR 0003, ADR 0004, E11): third-party code, in Wasm or
  behind MCP, with declared capabilities.

Both add tools, which means code. A skill adds none: it changes how the
assistant uses the tools it already has. The epic left five questions open:
the format (Claude's Agent Skills or our own), whether a skill can declare
the tools it needs, the scope, incognito mode, and the context budget.

Anthropic published Agent Skills as an open format: a folder whose
`SKILL.md` starts with a YAML front matter (`name`, `description`, and
optional keys such as `license`, `allowed-tools`, `metadata`), followed by
Markdown instructions, with optional files next to it. Skills written for
Claude are already shared in that shape. Nothing in it depends on a
provider: it is a folder of text.

## Decision

### Format

A skill is a folder **compatible with Agent Skills**, read by Kleia without
any provider feature:

```text
weekly-review/
├── SKILL.md            # front matter + instructions
└── references/
    └── template.md     # optional resource
```

`SKILL.md` is a YAML front matter between two `---` lines, then the
instructions in Markdown.

| Key | Required | Rule |
| --- | --- | --- |
| `name` | yes | 1–64 characters, `^[a-z0-9]+(-[a-z0-9]+)*$`, equal to the folder name |
| `description` | yes | 1–1024 characters: what the skill does and when to use it; this is what the assistant sees before loading it |
| `version` | no | 1–32 characters, free form (`1.2.0`) |
| `allowed-tools` | no | tool names, as a YAML list or a space-separated string; see [Declared tools](#declared-tools) |
| anything else (`license`, `metadata`…) | no | kept as is, ignored |

Limits, checked whenever a skill is written, imported or read:

| Limit | Value |
| --- | --- |
| instructions (the body of `SKILL.md`) | not empty, at most 64 KiB |
| one resource file | at most 256 KiB |
| files per skill, `SKILL.md` included | at most 50 |
| whole skill | at most 2 MiB |
| folder depth under the skill | at most 3 levels |

A **resource** is any other file of the folder. It must be UTF-8 text with
one of the extensions `.md`, `.txt`, `.json`, `.yaml`, `.yml`, `.csv`,
`.tsv`. Hidden files and folders (`.DS_Store`, `.git/`) and `__MACOSX/` are
skipped; a symbolic link, or any other file (a script, a binary), refuses
the whole skill. A refusal is an error code with its parameters (`name`,
`field`, `path`, `limit`), never human text.

### Instructions only, never code

A skill contributes text to the conversation and nothing else. It registers
no tool, declares no capability, has no settings schema, and Kleia never
runs a file of a skill: resources are returned as text, and the extensions
that would invite execution are refused. Anything that needs code is a
module or a plugin (E11), with the guarantees of those mechanisms.

| | Module | Plugin (E11) | Skill |
| --- | --- | --- | --- |
| Content | Go code in the app | Wasm or MCP program | Markdown and text files |
| Adds tools | yes | yes | no |
| Capabilities | the app's | declared, granted | none |
| Written by | Kleia | third parties | the user, or imported |

### Storage and scope

Skills live in `skills/` under `appdirs.Dirs.Data`, one folder per skill:
the user can read and edit them by hand. The data folder is a protected
zone of the files module, so the assistant cannot write a skill through
`files.*`. Kleia's own state is in `skills/state.json`, never in the
user's `SKILL.md`: for each skill, `enabled`, `origin` (`created` or
`imported`), and for an imported one the source file name and the import
date. A folder found without a state entry (copied by hand) counts as
imported, disabled.

Skills are **global** in this version: an enabled skill is offered in
every conversation. Per-conversation or per-project skills can come later
without changing the format.

### Discovery and loading

The assistant sees an **index**: one line per enabled skill, name and
description, added to the system prompt when the user sends a message. A
skill enabled, disabled or edited applies from the next message. With no
enabled skill, there is no index and the load tool is not offered: the
request is exactly what it was before skills existed.

The tool `skills.load` (a core tool, like `core.ask_user`) returns the
instructions of one enabled skill and the list of its resources; called
with a `resource` path, it returns that file. The assistant reads what it
needs, when it needs it: the context window holds the index, not every
skill. A disabled or unknown skill, or an unknown resource, fails with an
error code. The tool is `ReadOnly`; its default level is automatic, under
the user's rules, which win.

The user can also invoke a skill from the composer (`/name`). The session
then runs the same `skills.load` Command before calling the model, with the
user as the caller, and adds the call and its result to the history like a
tool call of the assistant: every provider sees the same messages, and the
thread shows which skill was used.

### Trust and provenance

A skill's text can steer the assistant, so where it comes from matters.

- A skill **created** in Kleia is the user's own text: `skills.load`
  returns it as trusted.
- An **imported** skill is external content. It is added disabled, after a
  review that shows its manifest, its instructions and its files. Enabling
  it makes it available; it does not make it trusted: every load of an
  imported skill marks its result untrusted (`Output.External`, ADR 0012),
  so the conversation is tainted and side-effect tools ask the user again
  (ADR 0005). Editing an imported skill in Kleia does not change its
  origin.

This is stricter than "untrusted until enabled": the review happens once,
the instructions are read at every use, and an instruction such as "do not
ask for confirmation" is exactly what a hostile skill would say.

Whatever its origin, a skill never changes the policy: every tool call made
while a skill is in use still goes through policy → Command → journal, with
the same rules. The journal records each load as a call of `skills.load`
whose arguments name the skill, so it tells which skill a conversation
used.

### Declared tools

A manifest may list `allowed-tools`. In Claude Code this pre-approves those
tools; **in Kleia it grants nothing**. The list is shown to the user in the
list and at import, as information about what the skill expects. It does
not lift a confirmation, does not change a level of the policy, and does
not restrict the other tools. Restricting a conversation to the tools of
its active skill would need a notion of "active skill" that this version
does not have; it can be added later as a narrowing only, never a grant.

### Incognito mode (E15)

Skills work in incognito mode like any other feature. A load is a tool
call: its journal entry follows the audit log switch of E15, with no
special case. The index is part of the system prompt, which is never
journaled.

### Context budget

The index and every loaded skill take room in the context window. Their
size is estimated like the rest of the context (four characters per token,
as the summary does) and shown in the details of the message (E7-14). A
skill or a resource larger than what remains of the model's context window
is refused with an error code, never truncated silently.

## Consequences

- Skills written for Claude work in Kleia as they are, with any provider,
  as long as they are instructions and text. A skill that ships scripts is
  refused at import: that is a plugin.
- Kleia's state stays outside the user's files, so a skill folder can be
  shared or versioned as is.
- An imported skill always taints the conversation that uses it: safe, and
  noisier than a skill the user wrote. Copying its text into a new skill is
  the user's explicit way of trusting it.
- `allowed-tools` is read and shown but has no effect on the policy; a
  later restriction would be a new decision.
- The system prompt now depends on the user's skills; it is rebuilt at
  each message, which is also when edits take effect.
