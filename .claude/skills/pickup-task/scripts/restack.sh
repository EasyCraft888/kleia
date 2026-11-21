#!/usr/bin/env bash
# Moves PRs stacked on a merged branch down onto the real base.
#
#   restack.sh --merged-branch <b> [--base main] [--dry-run]   # targeted
#   restack.sh --auto [--base main] [--dry-run]                # detects via gh
#
# For each open PR whose base == <merged branch>:
#   gh pr edit --base <base>
#   git rebase --onto origin/<base> <headRefOid of the merged PR> <branch>   (works even if the merged branch was deleted)
#   git push --force-with-lease
# A conflict aborts the rebase of THAT branch (--abort) and moves to the next one; exit 1 if any remain.
#
# Isolation: the rebase needs a checkout to put the branch in. It picks,
# in this order — (1) the worktree that already holds the branch, if clean;
# (2) the main checkout, if clean; (3) a throwaway worktree. So it NEVER
# moves the HEAD of a checkout where someone is working, and a dirty main
# checkout no longer prevents restacking.
set -uo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$SELF/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "not a git repository: $ROOT" >&2; exit 2; }
COMMON="$(git -C "$ROOT" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$COMMON" ] || COMMON="$(cd "$ROOT" && cd "$(git rev-parse --git-common-dir)" && pwd)"
MAIN="$(dirname "$COMMON")"
cd "$MAIN" || exit 2

CONFIG="${BOARD_CONFIG:-$MAIN/.claude/board.json}"
WTDIR="$MAIN/.claude/worktrees"
if [ -f "$CONFIG" ] && command -v jq >/dev/null 2>&1; then
  D=$(jq -r '.worktree.dir // ".claude/worktrees"' "$CONFIG")
  case "$D" in /*) WTDIR="$D" ;; *) WTDIR="$MAIN/$D" ;; esac
fi
SCRATCH="$WTDIR/.restack"

MERGED=""; BASE="main"; DRY=0; AUTO=0
while [ $# -gt 0 ]; do
  case "$1" in
    --merged-branch) MERGED="${2:?}"; shift 2 ;;
    --base) BASE="${2:?}"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    --auto) AUTO=1; shift ;;
    *) echo "usage: restack.sh (--merged-branch <b> | --auto) [--base main] [--dry-run]" >&2; exit 2 ;;
  esac
done
[ -n "$MERGED" ] || [ "$AUTO" -eq 1 ] || { echo "--merged-branch or --auto required" >&2; exit 2; }

run() { if [ "$DRY" -eq 1 ]; then echo "    [dry] $*"; else "$@"; fi; }

git fetch --quiet --prune origin || { echo "git fetch failed" >&2; exit 2; }

# SHA of the last commit of a merged branch, read from the PR (survives the branch's deletion)
merged_head_sha() {
  gh pr list --state merged --head "$1" --limit 1 --json headRefOid --jq '.[0].headRefOid // empty' 2>/dev/null
}

holder_of() {
  git worktree list --porcelain | awk -v want="refs/heads/$1" '
    /^worktree /{ p = substr($0, 10) }
    /^branch /  { if (substr($0, 8) == want) { print p; exit } }'
}
is_dirty() { [ -n "$(git -C "$1" status --porcelain 2>/dev/null)" ]; }

scratch_ready=0
ensure_scratch() {
  [ "$scratch_ready" -eq 1 ] && return 0
  mkdir -p "$(dirname "$SCRATCH")"
  git worktree add --detach --quiet "$SCRATCH" "origin/$BASE" >/dev/null 2>&1 || return 1
  scratch_ready=1
}
drop_scratch() {
  [ "$scratch_ready" -eq 1 ] || return 0
  git worktree remove --force "$SCRATCH" >/dev/null 2>&1
  git worktree prune >/dev/null 2>&1
  scratch_ready=0
}
trap drop_scratch EXIT

# List of "<num> <branch> <merged-base>" of the PRs to restack
if [ "$AUTO" -eq 1 ]; then
  CHILDREN=""
  while read -r NUM HEAD PBASE; do
    [ -z "${NUM:-}" ] && continue
    [ "$PBASE" = "$BASE" ] && continue
    if [ -n "$(merged_head_sha "$PBASE")" ]; then
      CHILDREN+="$NUM $HEAD $PBASE"$'\n'
    fi
  done < <(gh pr list --state open --limit 200 --json number,headRefName,baseRefName \
             --jq '.[] | "\(.number) \(.headRefName) \(.baseRefName)"' 2>/dev/null)
else
  CHILDREN=$(gh pr list --state open --base "$MERGED" --json number,headRefName \
             --jq ".[] | \"\(.number) \(.headRefName) $MERGED\"" 2>/dev/null)
fi
[ -z "${CHILDREN//[[:space:]]/}" ] && { echo "no PR to restack"; exit 0; }

FAILED=0
while read -r NUM BRANCH PBASE; do
  [ -z "${NUM:-}" ] && continue
  echo "PR #$NUM ($BRANCH, stacked on $PBASE)"
  ONTO_FROM=$(merged_head_sha "$PBASE")
  if [ -z "$ONTO_FROM" ]; then
    # no merged PR found for this base: fall back on the ref if it still exists
    if git rev-parse --verify --quiet "origin/$PBASE" >/dev/null; then ONTO_FROM="origin/$PBASE"
    else echo "    ⚠ cannot locate the merged branch '$PBASE' (neither merged PR nor ref) — skipped"; FAILED=1; continue; fi
  fi

  # Where to put the branch to rebase it, without stepping on anyone
  HOLDER="$(holder_of "$BRANCH")"; RESTORE=""
  if [ -n "$HOLDER" ]; then
    if is_dirty "$HOLDER"; then
      echo "    ⚠ '$BRANCH' is checked out in $HOLDER, with work in progress — skipped"
      echo "      (probably another agent: the restack will wait until it has pushed)"
      FAILED=1; continue
    fi
    DIR="$HOLDER"
  elif ! is_dirty "$MAIN"; then
    DIR="$MAIN"; RESTORE="$(git -C "$MAIN" rev-parse --abbrev-ref HEAD)"
  else
    if ensure_scratch; then DIR="$SCRATCH"
    else echo "    ⚠ main checkout dirty and throwaway worktree impossible — skipped"; FAILED=1; continue; fi
  fi

  run gh pr edit "$NUM" --base "$BASE" >/dev/null || { echo "    retarget failed"; FAILED=1; continue; }
  echo "    base → $BASE"
  if ! git rev-parse --verify --quiet "$BRANCH" >/dev/null; then
    run git branch --track "$BRANCH" "origin/$BRANCH" >/dev/null 2>&1
  fi
  if [ "$DRY" -eq 1 ]; then
    echo "    [dry] (in $DIR) git rebase --onto origin/$BASE $ONTO_FROM $BRANCH && git push --force-with-lease origin $BRANCH"; continue
  fi
  if git -C "$DIR" rebase --onto "origin/$BASE" "$ONTO_FROM" "$BRANCH" >/dev/null 2>&1; then
    if git -C "$DIR" push --force-with-lease origin "$BRANCH" >/dev/null 2>&1; then
      echo "    rebased onto origin/$BASE and pushed (in $DIR)"
    else
      echo "    ⚠ push refused (the branch moved remotely) — handle by hand"; FAILED=1
    fi
  else
    git -C "$DIR" rebase --abort >/dev/null 2>&1
    echo "    ⚠ rebase CONFLICT — aborted, resolve by hand"; FAILED=1
  fi
  [ -n "$RESTORE" ] && git -C "$DIR" switch --quiet "$RESTORE" 2>/dev/null
done <<< "$CHILDREN"

drop_scratch
[ "$FAILED" -eq 0 ] && echo "restack done" || echo "restack incomplete — see the ⚠ above"
exit "$FAILED"
