# A task's worktree

Read on demand from `SKILL.md` §7.

## Why

A task's code is never written in the main checkout. Each task gets its own
`git worktree`: its index, its HEAD, its installed dependencies. Two agents
can then work on the same machine without one's `git switch` making the
other's work vanish.

Cost: the time of `worktree.postCreate` (usually `.commands.install`), paid
once per task — which is why we pay it **after** the framing.

## What `worktree.sh create` does

Writes **the path on stdout, the narration on stderr** (so `WT=$(…)` gives the
root). Creates the branch (`git worktree add -b`, base `origin/main` or
`origin/<upstream-branch>`), copies the ignored files listed in
`worktree.copy` (`.env` & co), then runs `worktree.postCreate` (installing
dependencies).

- Worktree already there with the **right** branch → resume, returned as is.
- Already there with **another** branch, or the branch already checked out
  elsewhere → refuses and says who occupies the spot. Don't insist
  (`worktree.sh list`).
- `worktree.enabled: false` → `create` prints the main root and isolates
  nothing. On request only.

## Calling the scripts

Every command that touches the code targets `$WT`. The scripts themselves work
from any directory: they move to the root of the checkout that holds them.

Call them by their path in the **main checkout**, not through the worktree's
copy: that copy is the branch's, hence possibly older — you would run a stale
version of the protocol.

## Branch naming

`prefix` = `branch.prefix` mapped to the ticket's nature (feature → `feat`,
bug → `fix`, chore → `chore`…), `branch.default` otherwise. The id is
**mandatory** in the name, as is, case included. Slug: lowercase, ASCII,
hyphens, ~50 characters. A branch with the same name already there (local or
remote) → it is a resume.

## Giving the spot back

`worktree.sh remove <id>` **refuses** while uncommitted changes or unpushed
commits remain. That refusal says the PR does not contain all your work: look
before `--force`, and never force on a worktree that isn't yours.

`worktree.removeAfterPr: false` keeps it in place — useful to chain review
fixes; `worktree.sh doctor` then lists those whose PR is merged.

## What the worktree does not isolate

| Shared | Consequence |
|---|---|
| git refs and objects (a single `.git`) | a branch is checked out in **one** worktree at a time; `git push` stays global |
| the GitHub board | two agents may aim at the same task: the lock is the **claim**, not the file system |
| any machine resource of the repo (dev server, containers, local database, app data folders) | same ports, **same data** |

The last point bites as soon as the repo has such resources: two integration
suites or two `.commands.dev` launched in parallel fight over ports and data.
Don't relaunch a resource that is already running, and if another worktree is
at work (`worktree.sh list`), report it instead of running alongside it.
