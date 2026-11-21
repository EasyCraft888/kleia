#!/usr/bin/env bash
# Préflight de /pickup-task. Sort en 1 dès qu'une condition bloque le pickup.
# Usage: preflight.sh [--base <branche>]
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
FAIL=0
ok()   { printf '  \033[32mok\033[0m   %s\n' "$1"; }
bad()  { printf '  \033[31mNON\033[0m  %s\n' "$1"; FAIL=1; }
warn() { printf '  \033[33mwarn\033[0m %s\n' "$1"; }

BASE=""
[ "${1:-}" = "--base" ] && BASE="${2:-}"

echo "préflight pickup-task"

git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 && ok "dépôt git" || { bad "pas un dépôt git ($ROOT)"; exit 1; }
cd "$ROOT" || exit 1
CONFIG=".claude/board.json"

# --- config, lue tôt : l'isolation change la lecture des checks suivants -------
HAVE_JQ=0; command -v jq >/dev/null 2>&1 && HAVE_JQ=1
REPO=""; ISO=false; WTDIR=".claude/worktrees"
if [ -f "$CONFIG" ]; then
  if [ "$HAVE_JQ" -eq 1 ] && ! jq empty "$CONFIG" 2>/dev/null; then bad "$CONFIG: JSON invalide"
  else
    ok "config $CONFIG"
    if [ "$HAVE_JQ" -eq 1 ]; then
      REPO=$(jq -r '.repo // empty' "$CONFIG")
      ISO=$(jq -r '.worktree.enabled // false' "$CONFIG")
      WTDIR=$(jq -r '.worktree.dir // ".claude/worktrees"' "$CONFIG")
      [ -z "$BASE" ] && BASE=$(jq -r '.pr.base // empty' "$CONFIG")
      [ -z "$(jq -r '.assignee.login // empty' "$CONFIG")" ] && bad "config: 'assignee.login' manquant (login GitHub)"
    fi
  fi
else bad "$CONFIG absent — copier .claude/skills/pickup-task/config.example.json et le remplir"; fi

# --- propreté : ce qu'elle veut dire dépend d'où l'on est ---------------------
# Sommes-nous déjà DANS le worktree d'une tâche ? (git dir propre au worktree)
IN_TASK_WT=0
[ "$(git rev-parse --git-dir)" != "$(git rev-parse --git-common-dir)" ] && IN_TASK_WT=1

DIRTY="$(git status --porcelain)"
if [ -z "$DIRTY" ]; then ok "checkout propre ($ROOT)"
elif [ "$IN_TASK_WT" -eq 1 ]; then
  warn "checkout de tâche sale — normal si tu reprends ce travail en cours :"
  git status --short | sed 's/^/       /'
elif [ "$ISO" = "true" ]; then
  # L'isolation est précisément faite pour ça : le code de la tâche n'atterrira
  # pas ici. Un checkout principal sale n'est donc plus un blocage — mais il
  # signale souvent une autre session au travail : ne stash rien.
  warn "checkout principal sale — le pickup l'ignore (le code ira dans son propre worktree),"
  warn "mais c'est peut-être une autre session : ne stash rien, ne commite rien qui ne soit pas à toi."
  git status --short | sed 's/^/       /'
else
  bad "checkout sale — commit/stash avant pickup (ou active worktree.enabled) :"; git status --short | sed 's/^/       /'
fi

if git remote get-url origin >/dev/null 2>&1; then ok "remote origin: $(git remote get-url origin)"
else bad "aucun remote 'origin' — impossible d'ouvrir une PR"; fi

GH_OK=0
if command -v gh >/dev/null 2>&1; then
  if gh auth status >/dev/null 2>&1; then ok "gh authentifié ($(gh api user -q .login 2>/dev/null || echo '?'))"; GH_OK=1
  else bad "gh non authentifié — 'gh auth login'"; fi
else bad "gh absent — https://cli.github.com"; fi

[ "$HAVE_JQ" -eq 1 ] && ok "jq" || bad "jq absent — requis par board.sh (brew install jq)"

# --- isolation : qui occupe quoi sur cette machine ----------------------------
if [ "$ISO" = "true" ]; then
  WTS=$(.claude/skills/pickup-task/scripts/worktree.sh list 2>/dev/null)
  if [ -n "$WTS" ]; then
    ok "isolation par worktree activée — checkouts vivants :"
    printf '%s\n' "$WTS" | sed 's/^/       /'
    BUSY=$(.claude/skills/pickup-task/scripts/worktree.sh list --json 2>/dev/null \
             | jq '[.[] | select(.kind == "tâche" and (.dirty or .unpushed))] | length' 2>/dev/null)
    BUSY="${BUSY:-0}"
    [ "$BUSY" -gt 0 ] && warn "$BUSY worktree(s) de tâche avec du travail en cours — probablement un autre agent : ne les touche pas"
  else warn "worktree.sh muet — isolation annoncée mais illisible"; fi
  mkdir -p "$WTDIR" 2>/dev/null && ok "répertoire des worktrees: $WTDIR" || bad "impossible de créer $WTDIR"
else
  warn "isolation par worktree désactivée (worktree.enabled=false) — le code sera écrit dans le checkout courant"
fi

# --- le tableau : les issues ---------------------------------------------------
if [ "$GH_OK" -eq 1 ]; then
  [ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
  if [ -n "$REPO" ]; then
    HASISSUES=$(gh repo view "$REPO" --json hasIssuesEnabled -q .hasIssuesEnabled 2>/dev/null)
    [ "$HASISSUES" = "true" ] && ok "issues activées sur $REPO" || bad "issues désactivées sur $REPO — le tableau n'existe pas"

    # quota : le mur est à 5000 lectures/h et 500 créations/h ; on le regarde,
    # on ne le devine pas. Un pickup complet coûte ~15 lectures et ~8 écritures.
    REM=$(gh api rate_limit -q .resources.core.remaining 2>/dev/null)
    case "${REM:-}" in
      ''|*[!0-9]*) warn "quota GitHub illisible" ;;
      *) [ "$REM" -gt 200 ] && ok "quota GitHub: $REM/5000 lectures restantes cette heure" \
                            || bad "quota GitHub bas ($REM) — attendre le reset ($(gh api rate_limit -q .resources.core.reset 2>/dev/null | xargs -I{} date -r {} '+%H:%M' 2>/dev/null))" ;;
    esac

    if .claude/skills/pickup-task/scripts/board.sh doctor >/tmp/pickup-doctor.$$ 2>&1; then
      ok "tableau — $(sed -n '$p' /tmp/pickup-doctor.$$)"
    else bad "tableau incohérent:"; sed 's/^/       /' /tmp/pickup-doctor.$$; fi
    grep '^⚠' /tmp/pickup-doctor.$$ | sed 's/^/       /'
    rm -f /tmp/pickup-doctor.$$

    # La projection sur le GitHub Project ne bloque JAMAIS un pickup : le
    # tableau vit sans elle. Elle se signale, et `board.sh project sync` répare.
    if [ "$HAVE_JQ" -eq 1 ] && [ "$(jq -r '.project.enabled // false' "$CONFIG" 2>/dev/null)" = "true" ]; then
      if PDOC=$(.claude/skills/pickup-task/scripts/project.sh doctor 2>&1); then
        ok "projet — $(printf '%s' "$PDOC" | sed -n '1s/^✓ projet : //p')"
        printf '%s\n' "$PDOC" | grep -E '^[1-9][0-9]* carte' | sed 's/^/       ⚠ /'
      else
        warn "projection sur le GitHub Project indisponible — non bloquant :"
        printf '%s\n' "$PDOC" | grep -v '^✓' | sed 's/^/       /'
      fi
    fi
  else bad "dépôt GitHub indéterminé (config .repo, ou 'gh repo view')"; fi
fi

BASE="${BASE:-main}"
if git fetch --quiet origin 2>/dev/null; then
  if git rev-parse --verify --quiet "origin/$BASE" >/dev/null; then
    ok "base origin/$BASE à jour"
    CUR=$(git rev-parse --abbrev-ref HEAD)
    if [ "$ISO" != "true" ] && [ "$CUR" != "$BASE" ]; then
      warn "branche courante '$CUR' ≠ base '$BASE' (la nouvelle branche partira de origin/$BASE)"
    fi
  else bad "origin/$BASE introuvable"; fi
else warn "git fetch impossible (réseau ?) — la base peut être périmée"; fi

echo
if [ "$FAIL" -eq 0 ]; then echo "préflight OK — pickup autorisé"; else echo "préflight ÉCHOUÉ — ne pas prendre de tâche"; fi
exit "$FAIL"
