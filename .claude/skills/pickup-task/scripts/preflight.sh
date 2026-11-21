#!/usr/bin/env bash
# /pickup-task preflight. Exits 1 as soon as a condition blocks the pickup.
# Usage: preflight.sh [--base <branch>]
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
FAIL=0
ok()   { printf '  \033[32mok\033[0m   %s\n' "$1"; }
bad()  { printf '  \033[31mNO\033[0m   %s\n' "$1"; FAIL=1; }
warn() { printf '  \033[33mwarn\033[0m %s\n' "$1"; }

BASE=""
[ "${1:-}" = "--base" ] && BASE="${2:-}"

echo "pickup-task preflight"

git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 && ok "git repository" || { bad "not a git repository ($ROOT)"; exit 1; }
cd "$ROOT" || exit 1
CONFIG=".claude/board.json"

# --- config, read early: isolation changes how the following checks read ----
HAVE_JQ=0; command -v jq >/dev/null 2>&1 && HAVE_JQ=1
REPO=""; ISO=false; WTDIR=".claude/worktrees"
if [ -f "$CONFIG" ]; then
  if [ "$HAVE_JQ" -eq 1 ] && ! jq empty "$CONFIG" 2>/dev/null; then bad "$CONFIG: invalid JSON"
  else
    ok "config $CONFIG"
    if [ "$HAVE_JQ" -eq 1 ]; then
      REPO=$(jq -r '.repo // empty' "$CONFIG")
      ISO=$(jq -r '.worktree.enabled // false' "$CONFIG")
      WTDIR=$(jq -r '.worktree.dir // ".claude/worktrees"' "$CONFIG")
      [ -z "$BASE" ] && BASE=$(jq -r '.pr.base // empty' "$CONFIG")
      [ -z "$(jq -r '.assignee.login // empty' "$CONFIG")" ] && bad "config: 'assignee.login' missing (GitHub login)"
    fi
  fi
else bad "$CONFIG missing — copy .claude/skills/pickup-task/config.example.json and fill it in"; fi

# --- cleanliness: what it means depends on where we are ----------------------
# Are we already INSIDE a task's worktree? (git dir specific to the worktree)
IN_TASK_WT=0
[ "$(git rev-parse --git-dir)" != "$(git rev-parse --git-common-dir)" ] && IN_TASK_WT=1

DIRTY="$(git status --porcelain)"
if [ -z "$DIRTY" ]; then ok "clean checkout ($ROOT)"
elif [ "$IN_TASK_WT" -eq 1 ]; then
  warn "dirty task checkout — normal if you are resuming this work in progress:"
  git status --short | sed 's/^/       /'
elif [ "$ISO" = "true" ]; then
  # Isolation is made precisely for this: the task's code will not land
  # here. A dirty main checkout is therefore no longer a blocker — but it
  # often signals another session at work: stash nothing.
  warn "main checkout dirty — the pickup ignores it (the code goes into its own worktree),"
  warn "but it may be another session: stash nothing, commit nothing that is not yours."
  git status --short | sed 's/^/       /'
else
  bad "dirty checkout — commit/stash before pickup (or enable worktree.enabled):"; git status --short | sed 's/^/       /'
fi

if git remote get-url origin >/dev/null 2>&1; then ok "remote origin: $(git remote get-url origin)"
else bad "no 'origin' remote — cannot open a PR"; fi

GH_OK=0
if command -v gh >/dev/null 2>&1; then
  if gh auth status >/dev/null 2>&1; then ok "gh authenticated ($(gh api user -q .login 2>/dev/null || echo '?'))"; GH_OK=1
  else bad "gh not authenticated — 'gh auth login'"; fi
else bad "gh missing — https://cli.github.com"; fi

[ "$HAVE_JQ" -eq 1 ] && ok "jq" || bad "jq missing — required by board.sh (brew install jq)"

# --- isolation: who occupies what on this machine ----------------------------
if [ "$ISO" = "true" ]; then
  WTS=$(.claude/skills/pickup-task/scripts/worktree.sh list 2>/dev/null)
  if [ -n "$WTS" ]; then
    ok "worktree isolation enabled — live checkouts:"
    printf '%s\n' "$WTS" | sed 's/^/       /'
    BUSY=$(.claude/skills/pickup-task/scripts/worktree.sh list --json 2>/dev/null \
             | jq '[.[] | select(.kind == "task" and (.dirty or .unpushed))] | length' 2>/dev/null)
    BUSY="${BUSY:-0}"
    [ "$BUSY" -gt 0 ] && warn "$BUSY task worktree(s) with work in progress — probably another agent: don't touch them"
  else warn "worktree.sh silent — isolation announced but unreadable"; fi
  mkdir -p "$WTDIR" 2>/dev/null && ok "worktrees directory: $WTDIR" || bad "cannot create $WTDIR"
else
  warn "worktree isolation disabled (worktree.enabled=false) — code will be written in the current checkout"
fi

# --- the board: the issues ----------------------------------------------------
if [ "$GH_OK" -eq 1 ]; then
  [ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
  if [ -n "$REPO" ]; then
    HASISSUES=$(gh repo view "$REPO" --json hasIssuesEnabled -q .hasIssuesEnabled 2>/dev/null)
    [ "$HASISSUES" = "true" ] && ok "issues enabled on $REPO" || bad "issues disabled on $REPO — the board does not exist"

    # quota: the wall is 5000 reads/h and 500 creations/h; look at it,
    # don't guess it. A full pickup costs ~15 reads and ~8 writes.
    REM=$(gh api rate_limit -q .resources.core.remaining 2>/dev/null)
    case "${REM:-}" in
      ''|*[!0-9]*) warn "GitHub quota unreadable" ;;
      *) [ "$REM" -gt 200 ] && ok "GitHub quota: $REM/5000 reads left this hour" \
                            || bad "GitHub quota low ($REM) — wait for the reset ($(gh api rate_limit -q .resources.core.reset 2>/dev/null | xargs -I{} date -r {} '+%H:%M' 2>/dev/null))" ;;
    esac

    if .claude/skills/pickup-task/scripts/board.sh doctor >/tmp/pickup-doctor.$$ 2>&1; then
      ok "board — $(sed -n '$p' /tmp/pickup-doctor.$$)"
    else bad "board inconsistent:"; sed 's/^/       /' /tmp/pickup-doctor.$$; fi
    grep '^⚠' /tmp/pickup-doctor.$$ | sed 's/^/       /'
    rm -f /tmp/pickup-doctor.$$

    # The projection onto the GitHub Project NEVER blocks a pickup: the
    # board lives without it. It reports itself, and `board.sh project sync` repairs.
    if [ "$HAVE_JQ" -eq 1 ] && [ "$(jq -r '.project.enabled // false' "$CONFIG" 2>/dev/null)" = "true" ]; then
      if PDOC=$(.claude/skills/pickup-task/scripts/project.sh doctor 2>&1); then
        ok "project — $(printf '%s' "$PDOC" | sed -n '1s/^✓ project: //p')"
        printf '%s\n' "$PDOC" | grep -E '^[1-9][0-9]* card' | sed 's/^/       ⚠ /'
      else
        warn "projection onto the GitHub Project unavailable — not blocking:"
        printf '%s\n' "$PDOC" | grep -v '^✓' | sed 's/^/       /'
      fi
    fi
  else bad "GitHub repository unknown (config .repo, or 'gh repo view')"; fi
fi

BASE="${BASE:-main}"
if git fetch --quiet origin 2>/dev/null; then
  if git rev-parse --verify --quiet "origin/$BASE" >/dev/null; then
    ok "base origin/$BASE up to date"
    CUR=$(git rev-parse --abbrev-ref HEAD)
    if [ "$ISO" != "true" ] && [ "$CUR" != "$BASE" ]; then
      warn "current branch '$CUR' ≠ base '$BASE' (the new branch will start from origin/$BASE)"
    fi
  else bad "origin/$BASE not found"; fi
else warn "git fetch impossible (network?) — the base may be stale"; fi

echo
if [ "$FAIL" -eq 0 ]; then echo "preflight OK — pickup allowed"; else echo "preflight FAILED — do not take a task"; fi
exit "$FAIL"
