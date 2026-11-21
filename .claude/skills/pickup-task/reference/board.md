# The board — model, statuses, naming

Read on demand from `SKILL.md`. What lives here is the *why* and the details;
the procedure lives in the skill.

## Who writes what

| Where | Role | Who writes |
|---|---|---|
| issue **body** | authored content: acceptance criterion, demo path, scope, out of scope | the **human**, from GitHub — the skill never rewrites it |
| **labels** | status, epic, priority, awaiting-human | the skill, through `board.sh` |
| **comments** | the thread: pickup, framing, branch, PR | the skill, through `board.sh` |
| `blockedBy` relationships of the issue | the dependency graph | the human, from GitHub |

The `status:blocked` label is a **projection** the skill writes in passing,
never a source of truth it reads. The queue is a computation (SKILL §4).

## Canonical statuses

`ready`, `inProgress`, `inReview`, `blocked`, `done`.

- `ready` / `inProgress` / `inReview` / `blocked` = label `status:<status>` on
  an **open** issue;
- `done` = **closed** issue, with no status label;
- an open issue with no status label is read as `ready` (`doctor` reports it).

## Dependencies

`dependsOn` of T = the tasks that **block** T. On this repo
(`"dependencies": "relations"` in `board.json`) they are the issue's GitHub
`blockedBy` relationships, which `board.sh` reads and translates into task
ids; an upstream that is not a task of the board shows as `#<number>` and
blocks. `board.sh dep` only reads them. With `"dependencies": "marker"` they
live in the issue body instead — `<!-- backlog: deps=E7-1,E7-3 -->` — and
`board.sh dep` can write that marker.

The graph is **backlog design**: it belongs to the human. `board.sh dep`
exists to carry out an explicit request, not to "fix" what we believe is
missing. A dependency the framing reveals is **reported**.

## Epics

An epic is an **umbrella issue** carrying the `epic` label; `epic:E<n>` ties
each task to its epic. Epic issues — like those carrying `documentation` — are
excluded from the board by `labels.exclude`: never pickable. They are the
human's umbrella.

## The projection onto the GitHub Project

A human wants to see columns; GitHub draws no kanban from labels. So we feed a
GitHub Project (v2) as a **projection** — never as a source. Same rule as for
any derived status: it is not stored, and if it is stored somewhere, it is a
copy we recompute, not a truth we read back.

| | The board (issues + labels) | The GitHub Project |
|---|---|---|
| role | **the** source of truth | a view |
| who writes | `board.sh`, and only it | `project.sh`, from the board |
| who reads to decide | `queue`, `doctor`, reconciliation | **nobody** |
| when broken | nothing works any more | the board goes on, the view lags behind |

The mapping lives in `.claude/board.json` (`project.columns`), not in the
code:

| Board status | Key of `project.columns` (the column is its value) |
|---|---|
| `ready` | `ready` |
| `inProgress` | `inProgress` |
| `inReview` | `inReview` |
| `blocked`, or the `awaiting-human` label whatever the status | `blocked` / `awaitingHuman` |
| `done` | `done` |

Two guard rails, and they carry everything else:

1. **A `terminal` column belongs to the human.** Those columns are listed in
   `project.terminal` (often empty): a listed column is never written by a
   skill, and a card in it never leaves — neither through `place` nor
   through `sync`. `done` (column `project.columns.done`) is what the skill
   can observe: the PR is merged.
2. **A broken projection breaks nothing.** `board.sh` calls `place`
   best-effort and swallows the failure: a token without the `project` scope,
   a network outage, a column renamed by hand — the board transition goes
   through anyway. The drift is caught up in full at the next `sync`, which
   reconciliation runs at every invocation (SKILL §2).

The priority field (`project.fields.priority`, a number — an existing
single-select field stays the human's) and the epic field
(`project.fields.epic`) follow the same path, from the `priority:<n>` and
`epic:E<n>` labels: they make the board sortable and groupable, they decide
nothing. Issues outside the board (epics, docs) are **not** touched: their
card stays where the human put it.

Setup and config block: `setup.md` §3a.

## Cost: read widely, write little

GitHub doesn't ration reads: 5,000 requests/hour, plus a **separate** pot of
500 creations/hour (comments included, 80/minute). A full pickup costs ~15
reads and ~8 writes.

- **The whole board fits in one read**: `board.sh` runs a single
  `gh issue list` and computes the rest locally. A few seconds of cache;
  **every write invalidates it**, and `claim` / `status` reread fresh.
- **The state lives in no checkout**: nothing to ignore in `git status`, which
  makes restacks safe and lets several checkouts share the same board.
- **What is authoritative**: the issue body for content, `gh pr` for PRs, the
  labels for state. `inReview` label vs merged PR → the PR is right
  (SKILL §2).
- **One write per transition** on the board, plus one on the card. The
  projection reads nothing back: `place` takes the attribute from the cache
  already at hand. A full `sync` costs one read of the issues, one read of the
  project, and **only the cards that moved**.
- **Two sessions** are *detected* by the claim lock (SKILL §5), not prevented:
  the worktree isolates files, never the board.

## Task ↔ PR naming contract

We say it **three times**, because each channel has its own failure mode:

| Where | Form | Why |
|---|---|---|
| PR body | `Closes #<n>` | the only **active** channel: closes the issue on merge |
| branch name | `feat/E7-1-app-shell` | what `pr-state.sh` reads first |
| trailer of **every** commit | `Backlog: E7-1` | survives squash-merge |
| PR title | `E7-1 · App shell: …` | second channel for `pr-state.sh` |

The **issue** title carries the same id: `[<ID>] <title>` (the backlog
convention; `<ID> · <title>` is read too). An issue without that prefix
doesn't exist for `board.sh`. The epic is the `epic:<x>` label or, failing
that, the label matching `labels.epicPattern` (`E7`).

**`Closes #N` only closes the issue if the PR is merged into the default
branch.** A stacked PR closes nothing on merge: that is why reconciliation
(SKILL §2) stays the safety net and writes `done` itself.

Checkable at any time: `scripts/pr-state.sh --task E7-1`.
