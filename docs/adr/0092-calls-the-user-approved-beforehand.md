# 0092 – Calls the user approved beforehand

- Status: accepted
- Date: 2026-12-04
- Cites: [0005](0005-command-model.md), [0036](0036-incognito-mode.md), [0048](0048-configurable-contamination.md), [0079](0079-permission-constraints-and-requests.md), [0088](0088-artifacts.md)
- Amends: the "confirm" step of [0005](0005-command-model.md)

## Context

Some actions the user takes in Kleia's own window are a tool call the user
has already approved. The first is exporting a conversation as Markdown
(F1-9): the user chooses "Export" in the menu of the conversation, then
picks the path in the native save dialog. The file is written by the
`files.create` tool, through the security core, so the user's rules, the
allowed folders and the journal apply to it as to any write. Under a
"confirm" rule, the core would then ask the user to approve the write they
have just made, a second prompt for one gesture.

## Decision

- `command.Invocation.UserApproved` marks a call the user approved before
  it was made, in a native dialog, or a gesture of the same weight in
  Kleia's own window. The flag already
  exists for the page viewer's requests (`artifact.fetch`, ADR 0088), where
  `policy.Resolve` makes a call the rules would confirm automatic; this
  decision reuses it, and generalises what that resolution means.
- Only an adapter acting on the user's gesture sets it: the page viewer
  (ADR 0088), with no chain, never marked contaminated, and
  `ChatService.Export`, with the chain `[{user, "user"}]`, no call id, not
  contaminated. The agent path never does: the session,
  the agent loop, the sub-agents (which build a fresh invocation for each
  call) and the registry never set it, so a call the model made asks as
  before.
- Where the rules would confirm it (any rule, inside or outside its
  constraints), a call the user approved runs without the Approver: the
  resolution says so (`policy.Resolution.UserApproved`), and the call is
  journaled with the decision `approved` and its chain. A contaminated call
  with a side effect still asks: the contamination rule of `policy.Resolve`
  (tainted + side effect: "to confirm", ADR 0005, ADR 0048) is not answered
  by the gesture.
- Every other step applies unchanged: argument validation first, the
  conversation's rules, "forbidden" (by rule or by a constraint), the
  preparation, the constraints on what the call touches, the handler's own
  checks (the files tools' guard: allowed folders, Kleia's own folders),
  the timeout and the journal (none in incognito with the Audit log
  switch, ADR 0036).
- An escalated call (ADR 0088) still asks the Approver: the gesture does
  not show the escalation's reason.
- The call neither uses nor saves a grant: a "once" grant waiting in the
  conversation (ADR 0079) is left for the call it was given for, and no
  "for this session" approval is added.

## Consequences

- The user's "forbidden" still blocks their own export; a "confirm" rule is
  answered by the save dialog.
- An export is journaled as the user's call to `files.create`, with the
  digest of its arguments: `approved` where the rules would confirm it,
  automatic otherwise (`files.create` is automatic by default); the journal
  tells it from the model's writes by its chain.
- A new action of the same kind (a user's write from Kleia's own window)
  reuses the flag; it must be set only where a native dialog, or a gesture
  of the same weight, named the exact call.
