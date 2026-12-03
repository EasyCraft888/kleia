# 0079 – Permission constraints, permission requests and the contaminated-conversation permission

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the `project` grant scope)
- Date: 2026-11-27
- Amends: [0005](0005-command-model.md) in part (constraints, grants),
  [0048](0048-configurable-contamination.md) in part (approvals in a
  contaminated conversation), [0069](0069-conversation-settings-and-policy-resolution.md)
  in part (grant scopes)

## Context

A permission rule ([ADR 0005](0005-command-model.md),
[ADR 0069](0069-conversation-settings-and-policy-resolution.md)) gives a
tool one level, whatever it touches: `files.write` is automatic in every
folder, `email.send` asks for every recipient. The user cannot say
"automatic in `~/Projects`, ask anywhere else", nor "mail only my
colleagues".

The model can only run into a refusal or a confirmation. It cannot ask for
the permission it needs to do its task, so the user has to guess it and open
the settings.

In a contaminated conversation ([ADR 0048](0048-configurable-contamination.md))
the dialog offers "for this session" again behind a warning. That grant lives
in memory only, so the user approves the same tool again in every
contaminated conversation, and nothing tells apart "I trust this tool" from
"I trust this tool even when the conversation holds untrusted content".

Epic E27 adds constraints, a `permissions.request` tool, and a dedicated
permission for contaminated conversations. Epic E30 (projects) is not built
yet; this ADR leaves a place for it.

## Decision

### Constraints

A permission rule may carry **constraints** that bound what the tool may
touch:

| Kind | For | Matches |
| --- | --- | --- |
| `folders` | the files tools | every path of the call is the root or inside it, path element by path element, after the handler resolved it (absolute, cleaned) |
| `accounts` | the email tools | the account the call uses, its default resolved, by id |
| `recipients` | `email.send` | every `to`, `cc`, `bcc` address: an exact address, or `@domain` for every address of that domain (not its subdomains); case-insensitive |
| `domains` | `artifact.fetch` ([ADR 0088](0088-artifacts.md)) | the host the request reads from: the domain itself or any subdomain of it, an IP address only itself; case-insensitive. A public suffix of the Public Suffix List (`com`, `co.uk`, `github.io`) is refused at save, with `permissions.domain_public_suffix` `{domain}` |

```go
type PermissionRule struct {
    Pattern     string
    Level       PermissionLevel
    Constraints *Constraints // nil: none
}

type Constraints struct {
    Folders    []string
    Accounts   []string
    Recipients []string
    Domains    []string
    // Outside is the level of a call outside the constraints: confirm
    // (the default) or forbidden.
    Outside PermissionLevel
}
```

- **How they are checked.** A handler that can be constrained implements
  `command.Targeter`: `Targets(ctx, args) (ports.Targets, error)` returns the
  folders, account and recipients the call touches, from the prepared
  arguments. The core calls it after the preparation step (ADR 0021) and
  before the level is final; the handler never decides. An error refuses the
  call as invalid arguments. fsguard still checks every path: a constraint
  narrows the allowed folders, it never replaces them.
- **Resolution.** The longest-match rule is found as today. If it has
  constraints and the call has targets of a constrained kind, a call outside
  any of them gets `Outside` instead of the rule's level, with the new reason
  `ports.ReasonConstraint`; inside, the rule's level. A kind the tool does not
  declare does not apply to it. A tool is offered to the model by its rule's
  level (a constrained rule is never "forbidden" for the listing).
- **Valid rules.** Constraints on a forbidden rule, an `Outside` other than
  `confirm` or `forbidden`, an empty constraint list or a relative folder are
  refused at save, with the error code `settings.invalid_constraint`
  `{pattern, kind}`. Folders are saved absolute (`~` expanded).
- **With the ceiling.** Each side of ADR 0069's stricter-of is resolved with
  its own constraints, on the same targets, and the stricter result wins. So
  a conversation can narrow the ceiling's constraints and never widen them:
  a call outside the ceiling's folders asks, or is refused, whatever the
  conversation's rule says. The save check of ADR 0069 compares levels only;
  the runtime clamps the constraints.

### Grants

A **grant** is not a rule: it skips the question of a call that resolves to
`confirm`. It never applies to a forbidden tool (the refusal comes first,
ADR 0069) nor to a once-only tool. A grant may carry constraints; it then
covers only the calls inside them.

| Scope | Lives | Comes from |
| --- | --- | --- |
| once | memory, used by one call | a `permissions.request` answered "once" |
| session | memory, per conversation | "for this session" in a clean conversation (unchanged) |
| conversation | the conversation's settings | a `permissions.request`, or "always, even in contaminated conversations" |
| project | the project (E30) | the same, once E30 exists |
| defaults | the user's settings | "always, even in contaminated conversations" |

The clean session grant keeps its place: in a clean conversation, a tool
dialog still offers "once" and "for this session".

### The `permissions.request` tool

The model never changes a permission; it may ask for one.

- Arguments: `tool` (an exact registered tool name), `level` (`auto` or
  `confirm`), an optional `constraints` (the kinds above) and a `reason`.
- It is a core tool, built by `command.Core` like any tool, read-only
  (it changes nothing by itself: the user does). The user may forbid it like
  any tool; no rule or grant answers a request for the user: the dialog is
  always shown.
- **Answered without a dialog**: an unknown tool (`unknown_tool`); a tool
  the ceiling forbids (`forbidden`, ADR 0069: a forbidden tool stays
  forbidden); a once-only tool asked at `auto` (`once_only`); a level the
  call would already get (`already_allowed`).
- **The dialog** shows the tool, the level, the constraints and the reason,
  marked as the model's words. It offers:
  - **once**: a one-shot grant, in memory: the next call of the tool in this
    conversation, inside the constraints, gets the requested level;
  - **this conversation**: saves the rule (exact pattern, the level, the
    constraints) in the conversation's settings, through
    `policy.WithRule`. A conversation without settings first gets the copy
    of the user's rules a new conversation would (ADR 0069). Saving a
    granted rule does not forget the conversation's session grants;
  - **this project**: once E30 exists.
- **The ceiling rule.** A request above the ceiling (its level looser than
  the ceiling's for that tool and those constraints) cannot be granted for
  the conversation, which ADR 0069 would clamp anyway: only "once", or "this
  project" with E30. The dialog says why.
- **The answer** is a structured result (ADR 0011): `{status: granted |
  refused | already_allowed | forbidden | unknown_tool | once_only, scope,
  note}`, so the model knows whether to go on.

The core writes what the user granted through a new port:

```go
type PermissionGrants interface {
    GrantRule(ctx, conversation, PermissionRule) error           // "this conversation"
    GrantContaminated(ctx, conversation, Grant, scope Scope) error // conversation or defaults
}
```

carried by `command.Deps.Grants`; nil means only "once" is offered. The
adapter hides `kleia.db`, the incognito store and `config.yaml`. A write
error is returned to the model as a refusal (`command.grant_unsaved`): the
call never runs on a grant that was not saved.

### The contaminated-conversation permission

It replaces ADR 0048's "for this session" in a contaminated conversation.

- **Clean grants never cross.** Once a conversation is contaminated, none of
  these makes a call run without asking: a session grant given while clean,
  a user or conversation rule at `auto` for a side-effect tool (ADR 0005's
  escalation, unchanged), a rule granted by `permissions.request`. The call
  asks again.
- **The dedicated grant.** In a contaminated conversation, every approval
  dialog (a tool call to confirm, or a `permissions.request`) shows the
  warning banner and offers exactly **"yes, this time"** and **"yes, always,
  even in contaminated conversations"**, plus refuse. The second saves a
  dedicated grant (`Grant{Tool, Constraints}`) where the user chooses: this
  conversation, this project (E30), or the user's defaults. It then applies
  in contaminated conversations, and in clean ones, without asking. For a
  `permissions.request`, "always" also saves the requested rule in the
  conversation, as "this conversation" does.
- **Where they live.** `ports.Settings.ContaminatedGrants` (`config.yaml`
  `contaminated_grants:`), `ports.ConversationSettings.ContaminatedGrants`,
  the project with E30. Settings › Permissions, the project settings and the
  conversation panel list them apart from the rules, and let the user add or
  revoke one there directly.
- **The chain.** User defaults → project (ceiling) → conversation, as for the
  rules: a grant held by the defaults or the project covers a conversation
  unless that conversation's own rules made the tool stricter than the
  ceiling (its restriction wins); a grant held by the conversation covers
  it. A forbidden tool stays forbidden at every level.
- **What overrides a grant.** A dedicated grant is overridden only by a
  forbidden level; tightening a tool to confirm leaves its grants, which the
  user revokes in the same lists.
- **Once-only tools** stay once-only, contaminated or not: no grant of any
  kind applies to them, and their dialog offers "yes, this time" only.
- **The strict rule.** `contamination.session_approval: false` hides "yes,
  always" in the dialog; grants the user set in the settings still apply.
- `Resolution.Scopes` and `ports.Scope` gain `conversation`, `project` and
  `defaults`; `ports.Decision` gains `EvenContaminated`. ADR 0036 (incognito)
  is unchanged: an incognito conversation's grants live in its memory store.

### Journal

Every request, its answer and its scope, and every grant saved from a
dialog, is a journal entry (subject to incognito's audit switch, ADR 0036).
`ports.JournalEntry` gains `Grant *GrantRecord{Tool, Level, Scope,
EvenContaminated, Constraints}`; a call that ran on a grant is journaled with
the decision `granted` and the grant's scope. Constraint values (folders,
accounts, recipients) are kept in the grant record as policy metadata, never
argument content nor the model's reason, and are subject to the journal's
retention.

## Consequences

- A rule can be loose where it is safe and strict elsewhere, and a
  conversation can only narrow it.
- The model can say what it needs and why; the user answers in one dialog,
  and the answer is journaled. It never gets more than the ceiling for a
  conversation.
- Trusting a tool in contaminated conversations becomes an explicit, saved,
  revocable decision, instead of a session grant given again and again.
- Handlers that touch folders, accounts or recipients implement `Targeter`;
  a constrained kind they forget to declare does not apply to them, so the
  files and email tools are covered by unit tests.
- One more port in the core (`PermissionGrants`), and the approval request
  gains a permission view.
