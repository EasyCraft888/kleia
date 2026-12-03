# F7 open points, before closing the epic

Decided on 2026-12-03, after F7-10 (#608), in a design session over the
signals left by epic F7 (#586). Tickets: #620–#626.

**Intent**: close the gaps F7 left before the epic closes. The ones that
touch a promise to the user come first: never overwrite their edits without
asking, keep nothing of a deleted conversation, show the results.

## Decisions

- **The update race blocks the epic (F7-11, #620).** `artifact.update`
  checks the file's fingerprint in `Escalate`, but `Run` writes without
  comparing again: a file saved while the dialog is open is overwritten.
  - The fix is in the core: just before `Run`, `internal/command` calls
    `Escalate` again and compares the result with the escalation that was
    decided.
  - If they differ, the call fails with `command.changed_while_waiting` and
    nothing is written. There is no second dialog: the model reads the file
    again and calls again.
  - The fingerprint goes in a separate `Escalation` field (`State`): it is
    compared and journalled, never shown.
  - A window of a few milliseconds between the re-check and the write is
    accepted.
- **Netguard rule.** A separate `chore(F7-5)` commit adds the depguard rule
  "`internal/netguard` imports the standard library only". This tightens the
  rules.
- **Staged files (F11-6, #625).** Staged outputs share one 200 MiB budget,
  and the oldest are evicted first. An evicted handle answers
  `files.staged_expired`, distinct from not found.
- **Slide overflow.** The check stays as it is: a two-line 44 pt title does
  not fit python-pptx's default title box. Instead, a `fix(F7-9)` commit
  teaches the guide to keep a title on one line and to shorten it before
  splitting a slide. A two-line title is checked in PowerPoint first.
- **Approvals by domain (F7-12, #621), as in Claude Code.**
  - The viewer offers **Allow this time**, **Allow example.com, don't ask
    again** and **Refuse**.
  - "Don't ask again" is an allow rule on `artifact.fetch` with a new
    `domains` constraint kind (ADR 0079), shown and revoked in **Settings ›
    Permissions**.
  - A domain is the registrable domain from the Public Suffix List.
  - A contaminated page, or one changed outside Kleia, gets "this time" only.
  - `artifact_hosts` is dropped, and its approvals are not converted.
  - This replaces fingerprint-bound approvals, which asked again on every
    change and were never cleaned up.
- **ADRs, corrected in place (approved).**
  - ADR 0088: approval by domain, and the read limits (5 MiB and 20 s per
    request, 50 requests per opening).
  - ADR 0087: the `/in` suffix, `output_too_large` and the staged budget.
  - ADR 0005 / 0088: the re-check of F7-11.
- **Files in the code-run block (F11-5, #624).** The block shows the
  inputs' paths and the outputs' names and sizes. There is no Open button:
  `artifact.create` is the only way to keep a file.
- **Cards when steps are hidden (F7-13, #622).** With **Show the answers
  only**, the answer's text and the artifact cards show. The code, its
  output, its files and the other tool calls do not.
- **Origin logic.** A `refactor(F7-6)` commit gives an artifact's origin one
  place; behaviour is unchanged.
- **The unstable scenario.** `delegation.feature:714` becomes E37-5 (#626)
  and does not block F7. It failed once under load, and passed 60/60 alone,
  both before F7 and after.
- **LibreOffice and Keynote (F7-14, #623)** are the last ticket of the
  epic. The install is from a verified download; the checksum is never
  bypassed.

## Assumptions

- LibreOffice and Keynote open the files, since Microsoft Office, Numbers
  and Pages do. Not verified yet: that is F7-14.
- A two-line 44 pt title overflows in PowerPoint. This is inferred from the
  dimensions and checked before the guide changes.
- The unstable scenario is a race in the test step rather than in the
  product.

## Risks

- If LibreOffice still cannot be installed, F7-14 holds the epic open.
- A domain allowed for every clean page widens trust: a clean page showing
  sensitive data can send it in its requests to an already allowed domain.

## Out of scope

- A LibreOffice check in CI.
- Calibrating the overflow heuristic against PowerPoint.
- Opening or saving staged outputs from the code-run block.
- File locks.

## Order in F7

1. F7-11 (#620)
2. `chore(F7-5)`
3. `refactor(F7-6)`
4. `fix(F7-9)`
5. F7-12 (#621)
6. F7-13 (#622)
7. F7-14 (#623)

Outside F7: F11-5 (#624), F11-6 (#625), E37-5 (#626).
