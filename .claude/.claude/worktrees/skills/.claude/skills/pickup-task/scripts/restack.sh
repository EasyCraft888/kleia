#!/usr/bin/env bash
# Redescend les PR empilées sur une branche mergée vers la base réelle.
#
#   restack.sh --merged-branch <b> [--base main] [--dry-run]   # ciblé
#   restack.sh --auto [--base main] [--dry-run]                # détecte via gh
#
# Pour chaque PR ouverte dont la base == <branche mergée> :
#   gh pr edit --base <base>
#   git rebase --onto origin/<base> <headRefOid de la PR mergée> <branche>   (marche même si la branche mergée est supprimée)
#   git push --force-with-lease
# Un conflit interrompt le rebase de CETTE branche (--abort) et passe à la suivante ; sortie 1 s'il en reste.
#
# Isolation : le rebase a besoin d'un checkout pour poser la branche. Il choisit,
# dans cet ordre — (1) le worktree qui détient déjà la branche, s'il est propre ;
# (2) le checkout principal, s'il est propre ; (3) un worktree jetable. Il ne
# déplace donc JAMAIS le HEAD d'un checkout où quelqu'un travaille, et un
# checkout principal sale n'empêche plus de restacker.
set -uo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$SELF/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "pas un dépôt git: $ROOT" >&2; exit 2; }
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
[ -n "$MERGED" ] || [ "$AUTO" -eq 1 ] || { echo "--merged-branch ou --auto requis" >&2; exit 2; }

run() { if [ "$DRY" -eq 1 ]; then echo "    [dry] $*"; else "$@"; fi; }

git fetch --quiet --prune origin || { echo "git fetch a échoué" >&2; exit 2; }

# SHA du dernier commit d'une branche mergée, lu sur la PR (survit à la suppression de la branche)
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

# Liste "<num> <branche> <base-mergée>" des PR à restacker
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
[ -z "${CHILDREN//[[:space:]]/}" ] && { echo "aucune PR à restacker"; exit 0; }

FAILED=0
while read -r NUM BRANCH PBASE; do
  [ -z "${NUM:-}" ] && continue
  echo "PR #$NUM ($BRANCH, empilée sur $PBASE)"
  ONTO_FROM=$(merged_head_sha "$PBASE")
  if [ -z "$ONTO_FROM" ]; then
    # pas de PR mergée trouvée pour cette base : on retombe sur la ref si elle existe encore
    if git rev-parse --verify --quiet "origin/$PBASE" >/dev/null; then ONTO_FROM="origin/$PBASE"
    else echo "    ⚠ impossible de situer la branche mergée '$PBASE' (ni PR mergée, ni ref) — sautée"; FAILED=1; continue; fi
  fi

  # Où poser la branche pour la rebaser, sans marcher sur personne
  HOLDER="$(holder_of "$BRANCH")"; RESTORE=""
  if [ -n "$HOLDER" ]; then
    if is_dirty "$HOLDER"; then
      echo "    ⚠ '$BRANCH' est checkout dans $HOLDER, avec du travail en cours — sautée"
      echo "      (c'est probablement un autre agent : le restack attendra qu'il ait poussé)"
      FAILED=1; continue
    fi
    DIR="$HOLDER"
  elif ! is_dirty "$MAIN"; then
    DIR="$MAIN"; RESTORE="$(git -C "$MAIN" rev-parse --abbrev-ref HEAD)"
  else
    if ensure_scratch; then DIR="$SCRATCH"
    else echo "    ⚠ checkout principal sale et worktree jetable impossible — sautée"; FAILED=1; continue; fi
  fi

  run gh pr edit "$NUM" --base "$BASE" >/dev/null || { echo "    retarget échoué"; FAILED=1; continue; }
  echo "    base → $BASE"
  if ! git rev-parse --verify --quiet "$BRANCH" >/dev/null; then
    run git branch --track "$BRANCH" "origin/$BRANCH" >/dev/null 2>&1
  fi
  if [ "$DRY" -eq 1 ]; then
    echo "    [dry] (dans $DIR) git rebase --onto origin/$BASE $ONTO_FROM $BRANCH && git push --force-with-lease origin $BRANCH"; continue
  fi
  if git -C "$DIR" rebase --onto "origin/$BASE" "$ONTO_FROM" "$BRANCH" >/dev/null 2>&1; then
    if git -C "$DIR" push --force-with-lease origin "$BRANCH" >/dev/null 2>&1; then
      echo "    rebasée sur origin/$BASE et poussée (dans $DIR)"
    else
      echo "    ⚠ push refusé (la branche a bougé à distance) — à traiter à la main"; FAILED=1
    fi
  else
    git -C "$DIR" rebase --abort >/dev/null 2>&1
    echo "    ⚠ CONFLIT de rebase — abandonné, à résoudre à la main"; FAILED=1
  fi
  [ -n "$RESTORE" ] && git -C "$DIR" switch --quiet "$RESTORE" 2>/dev/null
done <<< "$CHILDREN"

drop_scratch
[ "$FAILED" -eq 0 ] && echo "restack terminé" || echo "restack incomplet — voir les ⚠ ci-dessus"
exit "$FAILED"
