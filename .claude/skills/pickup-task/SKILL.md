---
name: pickup-task
description: Takes a task from the GitHub backlog (the repo's issues) end to end — reconciles merged PRs, restacks chained PRs, computes the queue from dependencies, claims the task, has refine-task frame it (skeptical dev + PM + tech lead), creates a dedicated git worktree and its branch (on main or stacked on the upstream PR), has write-specs write the Gherkin acceptance scenarios, delegates the implementation to the coder agent, opens the PR and has review-pr review it until the compliant verdict — keeping the GitHub Project kanban view up to date at every transition. Use when the user says "take the next task", "pickup task", "tackle ticket S1-1", "tackle issue #18", "drain the backlog queue" (or in French "prends la prochaine tâche", "attaque le ticket S1-1"), or asks to chain backlog tasks.
argument-hint: [<taskId|#issue>] [--reconcile | --status | --drain] [--skip-refine] [--skip-specs] [--skip-review]
---

# pickup-task — from GitHub ticket to GitHub PR

> **GitHub target**: the repo `.repo` of `.claude/board.json`
> (`REPO=$(jq -r .repo .claude/board.json)`) and the project
> `.project.owner` #`.project.number`. Every `gh issue|pr` call passes
> `--repo "$REPO"`, every `gh api` targets `repos/$REPO/…` — never another repo
> nor another project.
>
> **What is specific to the repo** lives in `.claude/board.json` and nowhere
> else: `.commands.*` (install, check, test, acceptance…) for commands,
> `.product.*` (context, decisions, acceptance) for the authoritative
> documents. This skill names no command and no path of the product.

Loop: **reconcile → choose → claim → frame → branch → specify → implement →
PR → review → in review**. The board *is* the repo: one issue per task,
statuses as labels, the thread as comments. Model and cost:
`reference/board.md`.

Four rules carry the rest:

1. **The queue is a computation, not a status** (§4). The `status:blocked`
   label is a projection we write, never a truth we read.
2. **A PR in review no longer blocks anyone**: the dependent task starts on a
   **stacked** branch. The merge stays human, the waiting does not.
3. **We don't code a ticket we haven't framed** (§6), and **we don't implement
   what we haven't specified** (§7a): the framing freezes what we deliver, the
   scenarios freeze how we'll know it is delivered.
4. **We don't let a PR go without having it reviewed** (§8a). The merge stays
   human; the review does not.

## Invocation

| Command | Effect |
|---|---|
| `/pickup-task` | reconciles, then takes the head of the queue |
| `/pickup-task S1-1` | reconciles, then takes this task (`#18` works too) |
| `/pickup-task --reconcile` | reconciles and restacks only |
| `/pickup-task --status` | shows queue, stack and live checkouts; changes nothing |
| `/pickup-task --drain` | chains the pickable tasks (§9) |
| `--skip-refine` | skips the framing (§6) — on explicit request only, and the recap says so |
| `--skip-specs` | skips the acceptance scenarios (§7a) — same rule |
| `--skip-review` | opens the PR and stops, without review (§8a) — same rule |

## 0. Preflight

```bash
.claude/skills/pickup-task/scripts/preflight.sh
```

Checks repo, `origin`, `gh`, `jq`, issues enabled, quota, base up to date,
`.claude/board.json`, `board.sh doctor`, the projection onto the GitHub
Project, and the live checkouts. **On failure: stop.**

The projection **never** blocks: if it is unavailable (`project` scope
missing, network), the preflight says so as a `warn` and the pickup goes on.
The board lives without its view.

A dirty main checkout no longer blocks (the worktree isolates, §7) but stays a
signal: **stash nothing, commit nothing that isn't yours**. A task missing from
the board = an issue title without the `[<ID>] ` prefix (`<ID> · ` is read too);
fix the title, don't invent a workaround. Dependencies are the issue's GitHub
`blockedBy` relationships (`.dependencies` in `board.json`).

## 1. The two scripts

`board.sh` for the board, `worktree.sh` for the checkouts. Everything goes
through them — no improvised `gh issue edit`, no label set by hand.

The **GitHub Project** is not a third tool: it is a projection that `board.sh`
feeds on its own at every write. You never move a card, you change the status
and the card follows. Model: `reference/board.md`.

| Need | Command |
|---|---|
| state labels (new repo) | `board.sh bootstrap [--dry-run]` |
| the queue, with a verdict per task | `board.sh queue [--json]` |
| read a task (meta + body + thread) | `board.sh show <id>` |
| upstreams / downstreams | `board.sh deps <id>` |
| read / write dependencies | `board.sh dep <id> [--set a,b \| --add x]` — **never on your own initiative** |
| list by status | `board.sh list --status inReview` |
| claim (it is the lock, §5) | `board.sh claim <id>` |
| transition | `board.sh status <id> <status> -m "<reason>"` |
| record branch / PR | `board.sh branch <id> <b>` · `board.sh pr <id> <url>` |
| write to the thread | `board.sh comment <id> [-m "…" \| - <<'EOF'] [--kind framing\|framing-pending\|specs\|--human]` |
| reread the thread | `board.sh log <id>` |
| issue number | `board.sh num <id>` |
| board consistency | `board.sh doctor` |
| realign the kanban view | `board.sh project sync` — never by hand on GitHub |

## 2. Reconcile

At every invocation, before anything else. For each `inReview` task
(`board.sh list --status inReview`), find its PR (`pr-state.sh --task <id>`):

| PR state | What you do |
|---|---|
| merged | `status <id> done -m "PR #<n> merged"`, then **restack its children** (§3) |
| closed without merge | `status <id> ready -m "…"` (unassigns), a `comment` that explains, remote branch deleted if orphaned |
| open | nothing. `CHANGES_REQUESTED` or red CI → report it: that is human waiting, not the queue |
| no PR | anomaly: report, don't move. Usually an id missing from both branch name and title |

Then, once the transitions are written, realign the view:

```bash
scripts/board.sh project sync
```

One read, and only the cards that moved. It catches what a broken projection
(or a card moved by hand on GitHub) let slip — the projection being
best-effort, this `sync` **is** its safety net. A card in a terminal column
(`.project.terminal` in `board.json`, empty today) is never taken back: it
belongs to the human.

A task closed without going through `inReview` is `done`: don't reopen it. An
`inProgress` task of ours, with no branch, PR or activity, is a dead pickup:
suggest `ready`, don't do it unasked. An `inProgress` task assigned to someone
else is none of your business. Unblocking `blocked → ready` happens at claim
(§5), not in a sweep.

## 3. Restack after a merge

```bash
scripts/restack.sh --auto --base main                # detects via gh
scripts/restack.sh --merged-branch <b> --base main   # targeted
```

For each open PR whose base is merged: `gh pr edit <n> --repo "$REPO" --base main`,
`git rebase --onto origin/main <last-commit-of-the-merged-branch> <branch>`,
`git push --force-with-lease`.

**Rebase conflict → hard stop**: the script runs `--abort` and moves to the
next one; you write a `comment` on the task and report it. Never resolve a
restack conflict quietly.

## 4. Choose — the queue is a computation

```bash
scripts/board.sh queue [--json]
```

The script applies this table to every `ready` or `blocked` task, and sorts by
priority (`priority:<n>`, missing = 5) then issue number:

| Upstream state | `verdict` | Branch base |
|---|---|---|
| no upstream, or all `done` | `pickable` | `origin/main` |
| exactly one `inReview`, the rest `done` | `pickable-stack` (+ `stackedOn`) | the branch of that upstream's PR |
| ≥ 2 `inReview` | `blocked` | — |
| at least one `ready` / `blocked` / `inProgress` | `blocked` | — |
| label `awaiting-human` | `awaiting-human` | — |

Two unmerged upstreams make a graph, not a stack: say so, don't hack around it.
`awaiting-human` is lifted by `board.sh comment <id> --human -m "…"`, which
removes the label and lets the verdict fall back.

Before declaring a task pickable: a `blocked` candidate that the computation
says is pickable → the `claim` unblocks it (not before); a `ready` candidate
that the computation says is blocked → `status <id> blocked -m "<queue reason>"`.

An upstream's branch: `pr-state.sh --task <upstream>` → `headRefName` (never a
reconstructed name).

**Who goes first** — priority, then stack child, then issue number:

| Situation | Behaviour |
|---|---|
| task passed as argument | you take it after checking its verdict; otherwise you say why and stop |
| a single pickable | you take it, announcing it |
| a clear head | you take it **saying why** |
| several tied | **you ask**: short list (id, title, epic, position in the stack), and you wait |
| `--drain` | never a question — the order decides |

A tie broken by the issue number alone is a coin toss: don't present it as a
reasoned choice.

Refuse and explain if: task `inProgress` for someone else, scope marked "out
of MVP scope", or a non-code ticket that commits the human. A thin
description is not a reason to refuse — the framing will say so.

## 5. Claim

1. `board.sh claim <id>` — assigns, sets `status:inProgress`, writes the
   `pickup` entry, and **refuses** if the task is not `ready`/`blocked`
   (deliberate resume: `--resume`).
2. `board.sh comment <id> -m "🤖 pickup — base <base>, session <url>"`.
3. **Reread**: `claim` tells you if the claim is not confirmed. Not confirmed =
   another session → drop this task, take the next one.

## 6. Frame — `refine-task`

Tool `Skill`, `args: "<id> --no-human"` in `--drain` or in an autonomous
session; without `--no-human` if the user is around.

| Verdict | What you do |
|---|---|
| `frozen` | you go on (§7); **the framing is your contract, not the raw ticket** |
| `awaiting human` | `status <id> blocked -m "framing pending"`, **no branch**. Recap: the questions as they are. `--drain` → next; otherwise stop |
| `to re-slice` / `out of scope` | `status <id> ready -m "<verdict>"`. Stop (or next). You slice nothing, you don't rewrite the issue body |

The human's answer is recorded with `board.sh comment <id> --human`: that
command removes `awaiting-human`. A comment written by hand on GitHub does not
remove it — if you find one, answer it with a `--human` entry that quotes it.

## 7. Worktree, branch, commits

```bash
git fetch origin
WT=$(scripts/worktree.sh create <id> --branch <prefix>/<id>-<slug> --base <base>)
scripts/board.sh branch <id> <prefix>/<id>-<slug>
cd "$WT"   # all the code happens here, and nowhere else
```

Details (naming, resume, what the worktree does not isolate):
`reference/worktree.md`.

Once the worktree is created, **the acceptance scenarios are written before
the code** (§7a); the rest of this section describes the implementation that
turns them green.

**The implementation is delegated to the `coder` agent** (tool `Agent`,
`subagent_type: "coder"`). It only sees your message: the brief carries the
worktree's absolute path, the branch, the **full frozen framing**, the `specs`
entry from the thread, and what the upstream actually delivered. What follows
is what you put in that brief — and what you check its output against.

**Fallback** if `Agent type 'coder' not found` (agents are only loaded at
session start): a `general-purpose` agent whose message starts with "Read
`.claude/agents/coder.md` and adopt it in full…". Say so in the recap.

- **First commit = the framing's impacts on the design documents**
  (`.product.context`, `.product.decisions`), if any. The design moves before
  the code, in the same PR.
- **Vertical slice**: every layer needed, and only those. The issue's
  **acceptance criterion** and **demo path** are the contract.
- **DoD**: `.commands.check` green, success / failure / edge case covered, the
  non-negotiable rules of `CLAUDE.md` (if present) and of the
  `.product.context` documents respected, every README, design document or
  user doc made wrong fixed in the same commit.
- **The red already exists** (§7a): the implementation turns it green, it
  doesn't rewrite it. A scenario loosened to pass is a disguised regression —
  if it looks wrong to you, it gets settled, not worked around.
- Design flaw found along the way: fix the relevant `.product.context`
  document **and** record the decision under `.product.decisions` in the same
  commit, say so in the PR. No second meeting, unless it reopens a framing
  decision (then `refine-task` on that point).
- Conventional commits, a `Backlog: <id>` trailer on **every** commit, plus
  the harness trailers. No `Closes #N` in a commit — it belongs to the PR body.

Failure or out of reach: move the task back to `ready`, write a `comment`
saying what blocks, push the branch, stop. **Never leave a task abandoned in
`inProgress`.**

## 7a. Specify — `write-specs`

The framing froze **what we deliver**; the scenarios freeze **how we'll know
it is delivered**. They are written once the worktree is created (§7), and
before the first line of implementation.

Tool `Skill`, `args: "<id>"`. The skill checks its three gates itself (Gherkin
tooling, frozen framing, worktree), has the `qa-analyst` agent write the
`.feature` and its spec, proves the red and commits.

| Verdict | What you do |
|---|---|
| `scenarios written` | you go on (§7, implementation); **the scenarios are the contract** |
| `no scenario` (reasoned) | you go on: the slice has no observable behaviour, its ordinary unit tests are enough. The recap says so |
| `tooling missing` | you go on **without** scenarios, and you report it plainly: the Gherkin runner is gone from the repo, bringing it back is its own slice |
| `framing missing` | anomaly — §6 should have set it. Stop |

This skill writes no status and no label: one `kind: specs` entry in the
thread, and a commit of red tests in the worktree.

## 8. PR and handoff

```bash
git -C "$WT" push -u origin <branch>
gh pr create --repo "$REPO" --base <base> --title "<id> · <title>" --body-file <file>
scripts/board.sh pr <id> <url>
scripts/board.sh status <id> inReview -m "PR #<n>"
```

`--base` = `main`, or the upstream's branch if the PR is stacked. The body:

1. `Closes #<n>` on the first line (`board.sh num <id>`) — even on a stacked
   PR: it becomes active at restack;
2. **Framing**: the flow in one sentence, the decisions (Q → decision → who),
   the assumptions — copied from the thread, not rephrased;
3. what the slice does, how to check it (exact commands), the DoD ticked, the
   test that went from red to green;
4. if stacked: `> ⛓️ PR stacked on #<n> (<upstream task>). Merge after it.`

End with the required footer. **Don't skip `board.sh pr`**: it is what the
next run's reconciliation reads.

**Don't return the worktree here**: the review will need it. §8a returns it
(`worktree.sh remove <id>`), or you do, right away, with `--skip-review`.

Then §8a. The merge stays human — whatever happens.

## 8a. Review — `review-pr`

Tool `Skill`, `args: "<id>"`. The skill has the `pr-reviewer` agent review the
PR (it posts its findings as inline comments on GitHub), filters what deserves
fixing, has the `coder` agent handle it in a recreated worktree, pushes again,
and runs another pass. Three rounds at most.

| Verdict | What you do |
|---|---|
| `compliant` | stop. The task stays `inReview`: it waits for its human merge |
| `changes requested`, limit reached | stop, and **say so**: the open findings are on the PR, the task stays `inReview` |
| `contract disputed` / `blocked` | stop. Recap with the diagnosis as is. Don't change the status: it is not a pickup failure, it is an open question |

The task **never** leaves `inReview` because of the review: that status says
"there is a PR to merge", and it is still true. The worktree is returned by
that skill once everything is pushed.

## 9. `--drain` mode

- **one task in flight**, one worktree created (§7) and returned (§8a) per task;
- `write-specs` (§7a) runs normally; a `tooling missing` verdict doesn't stop
  the drain, it is reported once and the task goes on;
- `review-pr` (§8a) runs with its three-round limit; findings still open after
  the rounds don't stop the drain — they stay on the PR;
- the stacked PR starts from `origin/<upstream-branch>`, not from the
  upstream's worktree;
- `refine-task` in `--no-human`: whatever goes up puts the task in `blocked`
  and we move to the next one. The drain doesn't stop on a question, it stops
  on an **error**;
- immediate stop at the first failure or red preflight;
- limit `drain.maxTasksPerSession` (3), unless explicitly told otherwise;
- recap after each task, so the user can cut it short.

Beyond 3–4 stack levels, every merge triggers a full restack: say so instead
of stacking silently. A queue that empties as merges land:
`/loop 30m /pickup-task --reconcile` (reconciliation alone is safe to repeat;
taking a task is not).

## Final recap (always)

```
Reconciled : <id> (PR #<n> merged → #<issue> closed); restack: PR #<m> → main
Taken      : <id> (#<issue>) — "<title>"  [priority <p>, stack child of <upstream>]
Framing    : frozen — <q> questions (<x> product, <y> architecture), <t> round(s) · design impacts: <documents>
Scenarios  : <k> written, red — <feature> (feature + spec, commit <sha>)
Worktree   : .claude/worktrees/<id> (created, postCreate <duration> → returned after the review)
Branch     : <prefix>/<id>-<slug> (base: origin/main, <c> commits)
PR         : https://github.com/<repo>/pull/<m> → inReview (Closes #<issue>)
Review     : <r> round(s) — <b> blocking, <f> to fix → compliant (<i> inline comments)
Board      : <r> cards moved (<id> → Done, <id> → Todo)
Queue      : <p> pickable · <h> awaiting a human · <b> blocked
Quota      : <n>/5,000 reads left this hour
```
