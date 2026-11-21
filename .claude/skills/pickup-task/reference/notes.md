# Field notes — pickup-task (GitHub issues)

Gaps between what the skill assumes and what the repo really does. Fix them
as runs go rather than rediscovering them. What is specific to a repo
(commands, authoritative documents) goes in `.claude/board.json`
(`.commands`, `.product`), not here.

## Design choices (valid for any repo)

- **No markdown backlog.** The repo is the only source of truth:
  `board.sh bootstrap` only creates the state labels, and `doctor` compares
  nothing with a file — it checks the board's internal consistency.
- **Dependencies are writable** through `board.sh dep <id> [--set | --add]`.
  The underlying rule: the graph belongs to the human, the skill doesn't
  invent it; it carries it out on explicit request.
- **Epics are issues**, excluded from the queue by `labels.exclude`
  (`epic`, `documentation`…): they are the human's umbrella and are never
  pickable.
- **The invariants are the repo's**: the non-negotiable rules of `CLAUDE.md`
  (if present) and the `.product.context` documents. The `senior-pm`,
  `tech-lead`, `coder`, `qa-analyst` and `pr-reviewer` agents reread them
  instead of quoting them from memory.
- **The DoD** is the acceptance criterion and demo path written in each
  issue, plus a green `.commands.check` and the repo's definition of done.

## Verified points of attention

- **Two sessions can work in parallel on one repo.** The lock is the `claim`,
  not the file system. A dirty `git status` in the main checkout is often
  another session: stash nothing, commit nothing that isn't yours.
- **The worktree carries its own copy of `.claude/skills/`**, possibly stale.
  Always call the scripts by their path in the main checkout, and return the
  worktree as soon as the PR is pushed (SKILL §7).
- **`.gitignore` must ignore `worktree.dir`** (`.claude/worktrees/` by
  default): if `worktree.dir` changes, update the gitignore in the same
  commit.
- **A raw human comment does not remove `awaiting-human`** — the skill must
  record it with `comment --human` (refine-task §0).
- **bash 3.2 is macOS's default shell.** It breaks on an apostrophe inside
  `${VAR:?message}` and on a heredoc inside a command substitution. Two traps
  already hit while writing these scripts: don't reintroduce them.

## Observed gaps

_(to fill in as runs go)_
