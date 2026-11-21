#!/usr/bin/env bash
# Isolates a task in its own git worktree.
#
#   worktree.sh path <id>                                 the worktree's path (whether it exists or not)
#   worktree.sh create <id> --branch <b> [--base <ref>]   creates (or resumes) the task's worktree
#   worktree.sh list [--json]                             every checkout of the repo, ours marked
#   worktree.sh which <branch>                            which checkout holds this branch (empty if none)
#   worktree.sh remove <id> [--force]                     removes the task's worktree
#   worktree.sh prune                                     cleans up dead records
#   worktree.sh doctor                                    forgotten or dirty worktrees, or whose PR is merged
#
# Why: several agents may work on the same repo, on the same machine, at the
# same time. One checkout means one index and one HEAD: one agent's
# `git switch` makes the other's work vanish under its feet.
# One worktree per task gives each its own index, HEAD and dependencies.
#
# What stays SHARED, and no worktree isolates: git refs and objects (so
# branches and pushes), the GitHub board (the lock is the claim, see
# SKILL §5), and machine resources (dev server, local database: same ports, same
# data — see reference/worktree.md).
#
# Convention: stdout = the path, and nothing else. The narration goes to stderr.
# That is what makes `WT=$(worktree.sh create …)` usable as is.
set -uo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$SELF/../../../.." && pwd)"          # root of the checkout that holds this script
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "not a git repository: $ROOT" >&2; exit 2; }
command -v jq >/dev/null 2>&1 || { echo "jq required" >&2; exit 2; }

# The MAIN checkout, whichever one we are called from: task worktrees all
# live under it, never nested inside one another.
COMMON="$(git -C "$ROOT" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$COMMON" ] || COMMON="$(cd "$ROOT" && cd "$(git rev-parse --git-common-dir)" && pwd)"
MAIN="$(dirname "$COMMON")"

CONFIG="${BOARD_CONFIG:-$ROOT/.claude/board.json}"
[ -f "$CONFIG" ] || CONFIG="$MAIN/.claude/board.json"
[ -f "$CONFIG" ] || { echo "board.json config not found ($ROOT nor $MAIN)" >&2; exit 2; }

ENABLED=$(jq -r '.worktree.enabled // false' "$CONFIG")
WTDIR=$(jq -r '.worktree.dir // ".claude/worktrees"' "$CONFIG")
case "$WTDIR" in /*) ;; *) WTDIR="$MAIN/$WTDIR" ;; esac
BASE_DEFAULT=$(jq -r '.pr.base // "main"' "$CONFIG")

say() { printf '%s\n' "$*" >&2; }

# --- paths --------------------------------------------------------------------
wt_path() { printf '%s/%s\n' "$WTDIR" "$1"; }

# The checkout that holds a given branch (empty if nobody).
wt_which() {
  git -C "$MAIN" worktree list --porcelain | awk -v want="refs/heads/$1" '
    /^worktree /{ p = substr($0, 10) }
    /^branch /  { if (substr($0, 8) == want) { print p; exit } }'
}

wt_branch_of() {
  local b; b="$(git -C "$1" rev-parse --abbrev-ref HEAD 2>/dev/null)"
  # Detached HEAD: "HEAD" says nothing, the sha does. No accents here, the column
  # is aligned in bytes.
  [ "$b" = "HEAD" ] && b="(no branch: $(git -C "$1" rev-parse --short HEAD 2>/dev/null))"
  printf '%s\n' "$b"
}

is_dirty() { [ -n "$(git -C "$1" status --porcelain 2>/dev/null)" ]; }

# Commits that only exist there: neither pushed nor in the base.
unpushed() {
  local d="$1" up
  up=$(git -C "$d" rev-parse --abbrev-ref --symbolic-full-name '@{u}' 2>/dev/null)
  [ -n "$up" ] || up="origin/$BASE_DEFAULT"
  git -C "$d" rev-parse --verify --quiet "$up" >/dev/null 2>&1 || return 1
  [ -n "$(git -C "$d" log --oneline "$up..HEAD" 2>/dev/null)" ]
}

# --- create --------------------------------------------------------------------
cmd_create() {
  local id="${1:?task id required}"; shift
  local branch="" base="" post=1
  while [ $# -gt 0 ]; do
    case "$1" in
      --branch) branch="${2:?}"; shift 2 ;;
      --base)   base="${2:?}"; shift 2 ;;
      --no-post) post=0; shift ;;
      *) say "option inconnue: $1"; exit 2 ;;
    esac
  done
  [ -n "$branch" ] || { say "--branch required"; exit 2; }
  base="${base:-origin/$BASE_DEFAULT}"

  if [ "$ENABLED" != "true" ]; then
    say "worktree isolation disabled (worktree.enabled=false) — working in $MAIN"
    printf '%s\n' "$MAIN"; return 0
  fi

  local p; p="$(wt_path "$id")"

  # Already there? It is a resume, not an error — provided it really is the same branch.
  if [ -d "$p" ]; then
    local cur; cur="$(wt_branch_of "$p")"
    if [ "$cur" = "$branch" ]; then
      say "worktree existant repris : $p ($branch)"
      copy_ignored "$p"
      [ "$post" -eq 1 ] && [ ! -d "$p/node_modules" ] && run_post "$p"
      printf '%s\n' "$p"; return 0
    fi
    say "ERROR: $p already exists and holds '$cur', not '$branch'."
    say "       Another task occupies it, or a previous run left it there."
    say "       Handle by hand: worktree.sh remove $id (after checking)."
    exit 1
  fi

  # Is the branch already checked out elsewhere? git would refuse, but with a
  # less telling message than this one.
  local holder; holder="$(wt_which "$branch")"
  if [ -n "$holder" ]; then
    say "ERROR: branch '$branch' is already checked out in $holder"
    say "       (another agent, or a forgotten worktree: worktree.sh list)"
    exit 1
  fi

  mkdir -p "$WTDIR" || exit 1
  if git -C "$MAIN" rev-parse --verify --quiet "refs/heads/$branch" >/dev/null; then
    say "branch '$branch' exists — resuming"
    git -C "$MAIN" worktree add "$p" "$branch" >&2 || exit 1
  else
    git -C "$MAIN" worktree add -b "$branch" "$p" "$base" >&2 || exit 1
  fi
  say "worktree created: $p ($branch, base $base)"

  copy_ignored "$p"
  [ "$post" -eq 1 ] && run_post "$p"
  printf '%s\n' "$p"
}

# Files ignored by git don't exist in a fresh worktree (.env & co).
# Copy ONLY ignored files: a tracked file copied here would be born
# "modified" and make the worktree dirty from the very first second.
copy_ignored() {
  local p="$1" f n=0
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    [ -e "$MAIN/$f" ] || continue
    if git -C "$MAIN" ls-files --error-unmatch "$f" >/dev/null 2>&1; then
      say "  ⚠ '$f' is tracked by git — not copied (worktree.copy must list ignored files only)"
      continue
    fi
    mkdir -p "$p/$(dirname "$f")"
    cp -R "$MAIN/$f" "$p/$f" && n=$((n + 1))
  done < <(jq -r '.worktree.copy // [] | .[]' "$CONFIG")
  [ "$n" -gt 0 ] && say "  $n ignored file(s) copied from the main checkout"
  return 0
}

run_post() {
  local p="$1" c
  while IFS= read -r c; do
    [ -n "$c" ] || continue
    say "  $ $c"
    if ! (cd "$p" && eval "$c") >&2; then
      say "  ⚠ FAILURE of '$c' — the worktree exists but is not usable as is"
      return 1
    fi
  done < <(jq -r '.worktree.postCreate // [] | .[]' "$CONFIG")
  return 0
}

# --- list ----------------------------------------------------------------------
cmd_list() {
  local json=0; [ "${1:-}" = "--json" ] && json=1
  local rows="" p b kind dirty ahead id
  while read -r p; do
    [ -n "$p" ] || continue
    b="$(wt_branch_of "$p")"
    case "$p" in "$WTDIR"/*) kind="task"; id="$(basename "$p")" ;; "$MAIN") kind="main"; id="-" ;; *) kind="other"; id="-" ;; esac
    is_dirty "$p" && dirty=true || dirty=false
    unpushed "$p" && ahead=true || ahead=false
    rows+="$(printf '%s\t%s\t%s\t%s\t%s\t%s' "$id" "$kind" "$b" "$dirty" "$ahead" "$p")"$'\n'
  done < <(git -C "$MAIN" worktree list --porcelain | awk '/^worktree /{print substr($0,10)}')

  if [ "$json" -eq 1 ]; then
    printf '%s' "$rows" | jq -R -s 'split("\n") | map(select(length>0) | split("\t") |
      {id: .[0], kind: .[1], branch: .[2], dirty: (.[3]=="true"), unpushed: (.[4]=="true"), path: .[5]})'
    return 0
  fi
  # aligned columns: only ASCII is padded (printf counts bytes, not
  # characters — a non-ASCII letter would shift the next column).
  printf '%-14s %-44s %s\n' "CHECKOUT" "BRANCH" "STATE"
  while IFS=$'\t' read -r id kind b dirty ahead p; do
    [ -n "${id:-}" ] || continue
    local st="" who="$id"
    [ "$kind" = "main" ] && who="(main)"
    [ "$kind" = "other" ] && who="(outside dir)"
    [ "$dirty" = "true" ] && st="dirty"
    [ "$ahead" = "true" ] && st="${st:+$st, }unpushed"
    printf '%-14s %-44s %s\n' "$who" "$b" "${st:-clean}"
  done <<< "$rows"
}

# --- remove --------------------------------------------------------------------
cmd_remove() {
  local id="${1:?task id required}"; local force=0
  [ "${2:-}" = "--force" ] && force=1
  local p; p="$(wt_path "$id")"
  if [ ! -d "$p" ]; then say "no worktree for $id"; git -C "$MAIN" worktree prune; return 0; fi

  if [ "$force" -eq 0 ]; then
    if is_dirty "$p"; then
      say "ERROR: $p has uncommitted changes — nothing is removed."
      git -C "$p" status --short >&2
      say "       Commit, or accept the loss: worktree.sh remove $id --force"
      exit 1
    fi
    if unpushed "$p"; then
      say "ERROR: $p carries unpushed commits — nothing is removed."
      git -C "$p" log --oneline "@{u}..HEAD" 2>/dev/null | sed 's/^/       /' >&2
      say "       Push them first (git -C $p push), or --force."
      exit 1
    fi
  fi
  git -C "$MAIN" worktree remove ${force:+--force} "$p" >&2 || exit 1
  git -C "$MAIN" worktree prune
  say "worktree removed: $p"
}

# --- doctor --------------------------------------------------------------------
cmd_doctor() {
  git -C "$MAIN" worktree prune
  local n=0 p b dirty ahead pr
  while read -r p; do
    case "$p" in "$WTDIR"/*) ;; *) continue ;; esac
    n=$((n + 1))
    b="$(wt_branch_of "$p")"
    is_dirty "$p" && dirty=1 || dirty=0
    unpushed "$p" && ahead=1 || ahead=0
    pr=""
    if command -v gh >/dev/null 2>&1; then
      pr=$(gh pr list --head "$b" --state all --limit 1 --json number,state \
             --jq '.[0] | "\(.state) #\(.number)"' 2>/dev/null)
    fi
    printf '%s (%s)\n' "$(basename "$p")" "$b"
    [ "$dirty" -eq 1 ] && echo "   ⚠ uncommitted changes"
    [ "$ahead" -eq 1 ] && echo "   ⚠ unpushed commits"
    case "$pr" in
      MERGED*) [ "$dirty" -eq 0 ] && [ "$ahead" -eq 0 ] \
                 && echo "   PR $pr — worktree removable (worktree.sh remove $(basename "$p"))" \
                 || echo "   PR $pr, but work still lingers here" ;;
      CLOSED*) echo "   PR $pr — closed without merge, check before removing" ;;
      OPEN*)   echo "   PR $pr open — keep" ;;
      *)       echo "   no PR for this branch" ;;
    esac
  done < <(git -C "$MAIN" worktree list --porcelain | awk '/^worktree /{print substr($0,10)}')
  [ "$n" -eq 0 ] && echo "no task worktree"
  return 0
}

case "${1:-}" in
  path)   shift; wt_path "${1:?id required}" ;;
  create) shift; cmd_create "$@" ;;
  list)   shift; cmd_list "$@" ;;
  which)  shift; wt_which "${1:?branch required}" ;;
  remove) shift; cmd_remove "$@" ;;
  prune)  git -C "$MAIN" worktree prune && echo "prune ok" ;;
  doctor) cmd_doctor ;;
  *) sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2 ;;
esac
