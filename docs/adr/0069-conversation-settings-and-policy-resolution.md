# 0069 – Conversation settings and policy resolution

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the project in the resolution chain)
- Date: 2026-11-26
- Amends: [0005](0005-command-model.md) in part (permission resolution per
  conversation)

## Context

[ADR 0005](0005-command-model.md) gives the user one set of permission
rules: a tool is automatic, to confirm or forbidden for every conversation.
The `Command` reads the current policy itself, and no caller ever passes
one. Epic E26 lets one conversation work with tighter rules than another:
a conversation that reads untrusted mail with no file writes, or one that
never sends mail. Epic E30 adds projects, whose rules form a ceiling over
their conversations.

The guarantees of the core must hold: only the user sets a level, the
model never reads nor changes it, a forbidden tool is never offered, the
taint rule escalates automatic side effects, and once-only tools always
ask ([ADR 0021](0021-tool-preparation.md),
[ADR 0048](0048-configurable-contamination.md)).

## Decision

### The chain

**User defaults → project ceiling → conversation overrides.** Until E30
ships, the ceiling is the user's current defaults: the permission rules of
the settings, plus the built-in defaults of the core tools (`corePolicy`).
E30 inserts the project between the two; this ADR does not change.

### A conversation can only restrict

For each tool, the effective level is **the stricter of two independent
lookups**: the ceiling's and the conversation's, each the usual
longest-match of [ADR 0005](0005-command-model.md)'s rules
(`forbidden` > `confirm` > `auto`). The `Pattern` reported (journal,
approval window) is the stricter side's, the conversation's on a tie.

So a conversation can never make a tool looser than the ceiling. It can
tighten, and it can repeat what the ceiling says.

### A forbidden tool stays forbidden

A tool forbidden by the ceiling is forbidden in every conversation,
whatever the conversation's rules. A tool forbidden by the conversation
only is forbidden in that conversation. The refusal happens before any
session grant is looked up.

### Where the core finds a conversation's rules

The `Command` looks them up itself, in `Execute`, through a new port
`ports.ConversationPermissions`:

```go
Rules(ctx, conversation) (rules []PermissionRule, found bool, err error)
```

carried by `command.Deps.Permissions` (nil: the ceiling alone). No caller
passes a policy: the rule of ADR 0005 § Context holds.

- No conversation id, or a conversation without settings (`found` false):
  the ceiling alone, that is the user's current defaults.
- A lookup error: the call is refused, journaled, with the error code
  `command.conversation_settings_unavailable`. The core never falls back to
  the ceiling on an error: the conversation may be stricter.
- The incognito store (memory only, [ADR 0036](0036-incognito-mode.md)) and
  `kleia.db` are hidden behind the adapter.

### What the copy holds, and when the defaults change

A new conversation gets **a copy of the permission rules the user wrote**
(the `ports.Settings.Permissions` shape), at creation. The copy holds
neither the built-in defaults of the core tools, which both sides get from
`corePolicy`, nor the contamination settings, which stay user-level and
come from the ceiling only.

The conversation keeps its copy when the user's defaults change later:

- **defaults tightened**: applies at once in every conversation, through
  the ceiling;
- **defaults loosened**: applies to new conversations only, or to one the
  user resets to the defaults ("reset to my defaults" replaces its copy by
  the current rules). Settings › Permissions says so in one notice; there
  is no bulk "apply to open conversations".

A conversation without settings (created before E26) has no copy: it
follows the user's current defaults.

The interface marks what differs between a conversation and the user's
**current** defaults.

### The save check

Saving a conversation's rules is refused when one of them makes a
registered tool looser than the ceiling, with the error code
`settings.above_ceiling` and the params `{pattern, tool}`. A tool
registered later (a plugin, an MCP server) is clamped at runtime by the
stricter-of rule, whatever was saved.

### Session grants

The "for this session" approvals stay in memory, keyed by conversation,
tool and taint state ([ADR 0048](0048-configurable-contamination.md)).

- Changing the user's defaults still forgets them all (`Core.SetPolicy`):
  a tightening thus overrides every grant.
- Saving one conversation's settings, a reset included, forgets that
  conversation's grants only.
- A grant is not a rule and is not bound by the ceiling. It is kept because
  it already belongs to one conversation, and it only skips the question of
  a tool the user could approve anyway; replacing it would gain nothing
  until E27 adds grant scopes and persistence
  ([E27-1](https://github.com/EasyCraft888/kleia/issues/322)).

### Taint and once-only tools

Unchanged. The stricter-of level is resolved first, then the taint rule
escalates an automatic side effect, and a once-only tool offers "once"
only.

### Tools offered to the model

`registry.Tools` / `Offered` and `Command.Forbidden` take the conversation:
a tool forbidden in that conversation is not offered to its model. A lookup
failure while listing falls back to the ceiling (the call itself is still
refused by `Execute`). Sub-agents follow through their existing rule, the
tools the assistant offers now ([ADR 0059](0059-sub-agents.md),
[ADR 0063](0063-agent-profiles.md) unchanged); `agentprofile.Validate` is
unchanged, its forbidden list being the sub-agents' own, not the user's
rules.

### Only the user

The model never reads or changes these settings. They are stored with the
conversation in `kleia.db`, never in `config.yaml`, and changed only by the
user through a Wails service.

## Consequences

- One conversation can be locked down without touching the others, and no
  conversation can ever exceed the user's rules.
- The asymmetry is deliberate: a tightening is safe to apply everywhere, a
  loosening is not; the user loosens a running conversation explicitly.
- The core gains one port and one lookup per call; a lookup failure refuses
  rather than guesses.
- The built-in defaults must be part of both sides of the comparison, or
  every automatic core tool would silently become "to confirm" in a
  conversation with settings; a unit test pins it.
