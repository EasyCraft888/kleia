# 0016 – Edited arguments are reported to the model

- Status: accepted
- Date: 2026-11-21

## Context

The approval window lets the user edit a tool's arguments before approving
(`Decision.EditedArgs`, [ADR 0005](0005-modele-command.md)): the generated
form of a tool without a dedicated view ([ADR 0009](0009-generated-forms-json-schema.md)),
the files left to delete, and since E10-5 the email draft — recipients,
subject and body. The Command revalidates the edited arguments against the
schema and runs the tool with them.

Two gaps remained. The model was never told: it believed its own proposal
had run, and went on from a wrong premise ("I told Bob you'll see him on
Friday" when the user changed it to Saturday). And every argument was
editable, including those that decide *where* an action happens rather than
*what* it does: editing the sending account of an email in the window
changes the sender behind the user's own view of it.

## Decision

**The core reports an edit to the model, generically.** When the arguments
the user approved differ **in value** from the arguments shown for approval
(the prepared ones, [ADR 0014](0014-tool-preparation.md)), the Command marks
the result `Edited` — like `Untrusted`, set by the Command, never by the
handler — and the text sent to the model ends with:

```text
Note: the user edited the arguments before approving; the tool ran with: <the arguments, compact JSON>
```

The note follows the tool's result or its refusal, whenever the handler ran
with edited arguments. An answer equal in value to the proposal (the same
object re-encoded) is not an edit. There is no diff: the model compares with
its own call. Handlers are unaware of it; the journal is unchanged (its
`ArgsDigest` already digests the executed arguments).

**A tool may fix arguments.** A tool may declare in `Spec.Fixed` top-level
arguments the user cannot edit; the Command refuses (`invalid_args`, not
run) approved arguments that change them, compared with the prepared ones,
an absent argument being equal only to an absent one. `email.send` fixes
`account`.

**What the window shows beyond the arguments is a detail.** A `Preparer` may
return `Prepared.Details`, a string map the approval request carries
(`ApprovalRequest.Details`) for the window to show: the sender address of an
email draft (`from`). Details are neither run nor journaled.

## Consequences

- The model's next turn starts from what really happened.
- An edit costs a few more input tokens, once.
- A dedicated view must not offer to change a fixed argument: the backend
  would refuse it. The email draft shows the sender address read-only.
- Changing the account of an email is done by asking the assistant again,
  not in the window.
