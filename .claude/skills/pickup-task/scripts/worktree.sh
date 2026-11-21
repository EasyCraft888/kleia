#!/usr/bin/env bash
# Isolation d'une tâche dans son propre git worktree.
#
#   worktree.sh path <id>                                 chemin du worktree (qu'il existe ou non)
#   worktree.sh create <id> --branch <b> [--base <ref>]   crée (ou reprend) le worktree de la tâche
#   worktree.sh list [--json]                             tous les checkouts du dépôt, le nôtre marqué
#   worktree.sh which <branche>                           quel checkout détient cette branche (vide si aucun)
#   worktree.sh remove <id> [--force]                     supprime le worktree de la tâche
#   worktree.sh prune                                     nettoie les enregistrements morts
#   worktree.sh doctor                                    worktrees oubliés, sales, ou dont la PR est mergée
#
# Pourquoi : plusieurs agents peuvent travailler sur le même dépôt, sur la même
# machine, en même temps. Un seul checkout, c'est un seul index et un seul HEAD :
# le `git switch` de l'un fait disparaître le travail de l'autre sous ses pieds.
# Un worktree par tâche donne à chacun son index, son HEAD, ses dépendances.
#
# Ce qui reste PARTAGÉ, et qu'aucun worktree n'isole : les refs et les objets
# git (donc les branches et les pushs), le tableau GitHub (le verrou est le
# claim, cf. SKILL §5), et les ressources machine (serveur de dev, base locale : mêmes ports, mêmes
# données — cf. reference/worktree.md).
#
# Convention : stdout = le chemin, et rien d'autre. Le récit va sur stderr.
# C'est ce qui rend `WT=$(worktree.sh create …)` utilisable tel quel.
set -uo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$SELF/../../../.." && pwd)"          # racine du checkout qui porte ce script
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "pas un dépôt git: $ROOT" >&2; exit 2; }
command -v jq >/dev/null 2>&1 || { echo "jq requis" >&2; exit 2; }

# Le checkout PRINCIPAL, quel que soit celui d'où l'on nous appelle : les
# worktrees de tâche vivent tous sous lui, jamais imbriqués les uns dans les autres.
COMMON="$(git -C "$ROOT" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$COMMON" ] || COMMON="$(cd "$ROOT" && cd "$(git rev-parse --git-common-dir)" && pwd)"
MAIN="$(dirname "$COMMON")"

CONFIG="${BOARD_CONFIG:-$ROOT/.claude/board.json}"
[ -f "$CONFIG" ] || CONFIG="$MAIN/.claude/board.json"
[ -f "$CONFIG" ] || { echo "config board.json introuvable ($ROOT ni $MAIN)" >&2; exit 2; }

ENABLED=$(jq -r '.worktree.enabled // false' "$CONFIG")
WTDIR=$(jq -r '.worktree.dir // ".claude/worktrees"' "$CONFIG")
case "$WTDIR" in /*) ;; *) WTDIR="$MAIN/$WTDIR" ;; esac
BASE_DEFAULT=$(jq -r '.pr.base // "main"' "$CONFIG")

say() { printf '%s\n' "$*" >&2; }

# --- chemins -------------------------------------------------------------------
wt_path() { printf '%s/%s\n' "$WTDIR" "$1"; }

# Le checkout qui détient une branche donnée (vide si personne).
wt_which() {
  git -C "$MAIN" worktree list --porcelain | awk -v want="refs/heads/$1" '
    /^worktree /{ p = substr($0, 10) }
    /^branch /  { if (substr($0, 8) == want) { print p; exit } }'
}

wt_branch_of() {
  local b; b="$(git -C "$1" rev-parse --abbrev-ref HEAD 2>/dev/null)"
  # HEAD détaché : « HEAD » ne dit rien, le sha si. Pas d'accent ici, la colonne
  # est alignée en octets.
  [ "$b" = "HEAD" ] && b="(sans branche: $(git -C "$1" rev-parse --short HEAD 2>/dev/null))"
  printf '%s\n' "$b"
}

is_dirty() { [ -n "$(git -C "$1" status --porcelain 2>/dev/null)" ]; }

# Commits qui n'existent que là : ni poussés, ni dans la base.
unpushed() {
  local d="$1" up
  up=$(git -C "$d" rev-parse --abbrev-ref --symbolic-full-name '@{u}' 2>/dev/null)
  [ -n "$up" ] || up="origin/$BASE_DEFAULT"
  git -C "$d" rev-parse --verify --quiet "$up" >/dev/null 2>&1 || return 1
  [ -n "$(git -C "$d" log --oneline "$up..HEAD" 2>/dev/null)" ]
}

# --- create --------------------------------------------------------------------
cmd_create() {
  local id="${1:?id de tâche requis}"; shift
  local branch="" base="" post=1
  while [ $# -gt 0 ]; do
    case "$1" in
      --branch) branch="${2:?}"; shift 2 ;;
      --base)   base="${2:?}"; shift 2 ;;
      --no-post) post=0; shift ;;
      *) say "option inconnue: $1"; exit 2 ;;
    esac
  done
  [ -n "$branch" ] || { say "--branch requis"; exit 2; }
  base="${base:-origin/$BASE_DEFAULT}"

  if [ "$ENABLED" != "true" ]; then
    say "isolation par worktree désactivée (worktree.enabled=false) — travail dans $MAIN"
    printf '%s\n' "$MAIN"; return 0
  fi

  local p; p="$(wt_path "$id")"

  # Déjà là ? C'est une reprise, pas une erreur — à condition que ce soit bien la même branche.
  if [ -d "$p" ]; then
    local cur; cur="$(wt_branch_of "$p")"
    if [ "$cur" = "$branch" ]; then
      say "worktree existant repris : $p ($branch)"
      copy_ignored "$p"
      [ "$post" -eq 1 ] && [ ! -d "$p/node_modules" ] && run_post "$p"
      printf '%s\n' "$p"; return 0
    fi
    say "ERREUR: $p existe déjà et porte '$cur', pas '$branch'."
    say "        Une autre tâche l'occupe, ou un run précédent l'a laissé là."
    say "        À traiter à la main : worktree.sh remove $id (après vérification)."
    exit 1
  fi

  # La branche est-elle déjà sortie ailleurs ? git refuserait, mais avec un message
  # moins parlant que celui-ci.
  local holder; holder="$(wt_which "$branch")"
  if [ -n "$holder" ]; then
    say "ERREUR: la branche '$branch' est déjà checkout dans $holder"
    say "        (un autre agent, ou un worktree oublié : worktree.sh list)"
    exit 1
  fi

  mkdir -p "$WTDIR" || exit 1
  if git -C "$MAIN" rev-parse --verify --quiet "refs/heads/$branch" >/dev/null; then
    say "branche '$branch' existante — reprise"
    git -C "$MAIN" worktree add "$p" "$branch" >&2 || exit 1
  else
    git -C "$MAIN" worktree add -b "$branch" "$p" "$base" >&2 || exit 1
  fi
  say "worktree créé : $p ($branch, base $base)"

  copy_ignored "$p"
  [ "$post" -eq 1 ] && run_post "$p"
  printf '%s\n' "$p"
}

# Les fichiers ignorés par git n'existent pas dans un worktree neuf (.env & co).
# On ne copie QUE des fichiers ignorés : un fichier suivi copié ici naîtrait
# "modifié" et rendrait le worktree sale dès la première seconde.
copy_ignored() {
  local p="$1" f n=0
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    [ -e "$MAIN/$f" ] || continue
    if git -C "$MAIN" ls-files --error-unmatch "$f" >/dev/null 2>&1; then
      say "  ⚠ '$f' est suivi par git — non copié (worktree.copy ne doit lister que des fichiers ignorés)"
      continue
    fi
    mkdir -p "$p/$(dirname "$f")"
    cp -R "$MAIN/$f" "$p/$f" && n=$((n + 1))
  done < <(jq -r '.worktree.copy // [] | .[]' "$CONFIG")
  [ "$n" -gt 0 ] && say "  $n fichier(s) ignoré(s) recopié(s) depuis le checkout principal"
  return 0
}

run_post() {
  local p="$1" c
  while IFS= read -r c; do
    [ -n "$c" ] || continue
    say "  $ $c"
    if ! (cd "$p" && eval "$c") >&2; then
      say "  ⚠ ÉCHEC de '$c' — le worktree existe mais n'est pas utilisable en l'état"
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
    case "$p" in "$WTDIR"/*) kind="tâche"; id="$(basename "$p")" ;; "$MAIN") kind="principal"; id="-" ;; *) kind="autre"; id="-" ;; esac
    is_dirty "$p" && dirty=true || dirty=false
    unpushed "$p" && ahead=true || ahead=false
    rows+="$(printf '%s\t%s\t%s\t%s\t%s\t%s' "$id" "$kind" "$b" "$dirty" "$ahead" "$p")"$'\n'
  done < <(git -C "$MAIN" worktree list --porcelain | awk '/^worktree /{print substr($0,10)}')

  if [ "$json" -eq 1 ]; then
    printf '%s' "$rows" | jq -R -s 'split("\n") | map(select(length>0) | split("\t") |
      {id: .[0], kind: .[1], branch: .[2], dirty: (.[3]=="true"), unpushed: (.[4]=="true"), path: .[5]})'
    return 0
  fi
  # colonnes alignées : on ne cadre que de l'ASCII (printf compte des octets,
  # pas des caractères — un « â » décalerait la colonne suivante).
  printf '%-14s %-44s %s\n' "CHECKOUT" "BRANCHE" "ETAT"
  while IFS=$'\t' read -r id kind b dirty ahead p; do
    [ -n "${id:-}" ] || continue
    local st="" who="$id"
    [ "$kind" = "principal" ] && who="(principal)"
    [ "$kind" = "autre" ] && who="(hors dir)"
    [ "$dirty" = "true" ] && st="sale"
    [ "$ahead" = "true" ] && st="${st:+$st, }non poussé"
    printf '%-14s %-44s %s\n' "$who" "$b" "${st:-propre}"
  done <<< "$rows"
}

# --- remove --------------------------------------------------------------------
cmd_remove() {
  local id="${1:?id de tâche requis}"; local force=0
  [ "${2:-}" = "--force" ] && force=1
  local p; p="$(wt_path "$id")"
  if [ ! -d "$p" ]; then say "aucun worktree pour $id"; git -C "$MAIN" worktree prune; return 0; fi

  if [ "$force" -eq 0 ]; then
    if is_dirty "$p"; then
      say "ERREUR: $p a des modifications non commitées — rien n'est supprimé."
      git -C "$p" status --short >&2
      say "        Commite, ou assume la perte : worktree.sh remove $id --force"
      exit 1
    fi
    if unpushed "$p"; then
      say "ERREUR: $p porte des commits non poussés — rien n'est supprimé."
      git -C "$p" log --oneline "@{u}..HEAD" 2>/dev/null | sed 's/^/       /' >&2
      say "        Pousse-les d'abord (git -C $p push), ou --force."
      exit 1
    fi
  fi
  git -C "$MAIN" worktree remove ${force:+--force} "$p" >&2 || exit 1
  git -C "$MAIN" worktree prune
  say "worktree supprimé : $p"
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
    [ "$dirty" -eq 1 ] && echo "   ⚠ modifications non commitées"
    [ "$ahead" -eq 1 ] && echo "   ⚠ commits non poussés"
    case "$pr" in
      MERGED*) [ "$dirty" -eq 0 ] && [ "$ahead" -eq 0 ] \
                 && echo "   PR $pr — worktree supprimable (worktree.sh remove $(basename "$p"))" \
                 || echo "   PR $pr, mais du travail traîne encore ici" ;;
      CLOSED*) echo "   PR $pr — fermée sans merge, vérifier avant de supprimer" ;;
      OPEN*)   echo "   PR $pr ouverte — on garde" ;;
      *)       echo "   aucune PR pour cette branche" ;;
    esac
  done < <(git -C "$MAIN" worktree list --porcelain | awk '/^worktree /{print substr($0,10)}')
  [ "$n" -eq 0 ] && echo "aucun worktree de tâche"
  return 0
}

case "${1:-}" in
  path)   shift; wt_path "${1:?id requis}" ;;
  create) shift; cmd_create "$@" ;;
  list)   shift; cmd_list "$@" ;;
  which)  shift; wt_which "${1:?branche requise}" ;;
  remove) shift; cmd_remove "$@" ;;
  prune)  git -C "$MAIN" worktree prune && echo "prune ok" ;;
  doctor) cmd_doctor ;;
  *) sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2 ;;
esac
