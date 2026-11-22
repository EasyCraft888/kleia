# 0021 – Tool preparation before approval

- Status: accepted
- Date: 2026-11-22
- Amends: [ADR 0005](0005-modele-command.md) (order of `Execute`)

## Context

Some tools must complete their arguments before the user is asked to
approve them, so the approval window shows what will really run. `email.send`
called without an account sends from the only enabled account: the window
must show that account as the sender, not an empty field. The handler cannot
do it in `Run`, which only starts after the approval, and the model cannot be
trusted to fill it in.

## Decision

`internal/command` gets an optional interface, detected by type assertion
when the core wraps a handler:

```go
type Preparer interface {
    Prepare(ctx context.Context, args json.RawMessage) (Prepared, error)
}

type Prepared struct {
    Args json.RawMessage
}
```

- **Order of `Execute`**: integrity → validation → policy → forbidden ⇒
  stop → **prepare** → confirm or auto → run → journal → untrusted marking.
  `Prepare` is never called for a forbidden tool, or for arguments the
  schema refuses; it is called on both the confirm and the auto path.
- **Prepared arguments**: non-empty `Prepared.Args` replace the model's
  arguments. They are normalized and revalidated against the schema, then
  approved, run and journaled. Prepared arguments the schema refuses end
  the call with `failed` (a bug of the tool).
- **Errors**: a `Prepare` error wrapping `ErrInvalidArgs` ends the call with
  `invalid_args`, any other error (or a panic) with `failed`, before any
  approval: decision `none`, journal outcome `not_run` or `error`.
- **Contract**: `Prepare` is read-only, local and fast (settings and secrets
  only), with no network and no side effect, under the call's context.
- **Details** (built by E10-5): `Prepared.Details` (a map of string data,
  never human text) is passed to the Approver as
  `ApprovalRequest.Details` for the tool's view; it is not journaled.
  `EditedArgs`, `Spec.Fixed` and the edited notice compare against the
  prepared arguments.
- **Plugins cannot prepare in V0**: the plugin relay does not implement
  `Preparer`.

The same change lets a tool restrict its approvals to "once"
(`Spec.OnceOnly`, human decision for `email.send`): the approval request
offers only "once", and no "for this session" grant ever covers the tool.

## Consequences

- The approval window always shows the arguments that will run.
- The security core keeps one path for every tool: preparation is a step of
  `Execute`, covered by the core's unit tests (called, not called when
  forbidden, auto path, revalidation, errors).
- A slow or side-effecting `Prepare` would break the contract: it is a point
  of review, like `Effects`.
