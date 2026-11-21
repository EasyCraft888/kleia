#!/usr/bin/env bash
# Le tableau de bord : lecture et écriture de l'état des tâches, sur les issues GitHub.
#
#   board.sh bootstrap [--dry-run]               crée les labels d'état sur le dépôt
#   board.sh list [--status <s>] [--json]        toutes les tâches, ou celles d'un statut
#   board.sh show <id> [--json]                  méta + description + fil
#   board.sh deps <id>                           amonts et avals, avec leur statut
#   board.sh queue [--all] [--json]              LA FILE : verdict calculé par tâche (§4)
#   board.sh claim <id> [--resume]               ready|blocked -> inProgress + assignee
#   board.sh status <id> <statut> [-m txt]       transition explicite
#   board.sh branch <id> <branche>               note la branche dans le fil
#   board.sh pr <id> <url>                       note la PR dans le fil
#   board.sh comment <id> (-m txt | -) [--kind <k>|--human]   ajoute une entrée au fil
#   board.sh log <id>                            le fil de la tâche
#   board.sh num <id>                            le numéro d'issue (pour `Closes #N`)
#   board.sh dep <id> [--set a,b | --add x]      lit/écrit les dépendances (corps de l'issue)
#   board.sh project <sous-commande>             la projection sur le GitHub Project
#   board.sh doctor                              cohérence interne du tableau
#
# Statuts canoniques : ready | inProgress | inReview | blocked | done
#   ready/inProgress/inReview/blocked = label `status:<statut>` sur une issue ouverte
#   done                              = issue fermée (aucun label de statut)
# Kinds de fil utilisés par les skills : pickup, branch, cadrage, cadrage-attente,
# human, pr, reconcile, note. `cadrage-attente` pose le label `attente-humain`,
# `human` le retire — c'est ce label que lit le calcul de la file.
#
# Le GitHub Project (v2) est une PROJECTION : toute écriture d'ici replace la
# carte (best-effort — une projection en panne ne casse jamais une transition),
# et `project.sh sync` répare la dérive. Rien ne le relit pour décider.
#
# Le dépôt GitHub est la SEULE source de vérité : pas de backlog markdown, pas de
# fichier d'état. Une tâche est une issue dont le titre commence par « <ID> · »
# et qui ne porte aucun label de `labels.exclude` (les epics et la doc n'en sont
# pas). Les dépendances vivent dans le corps, en marqueur `deps=<ids>`.
set -uo pipefail
# On se replace sur la racine du checkout qui porte CE script, jamais sur le
# répertoire courant : les commandes sont lancées aussi bien depuis le checkout
# principal que depuis le worktree d'une tâche (SKILL §7).
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "pas un dépôt git: $ROOT" >&2; exit 2; }
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq requis" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh requis" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
[ "${1:-}" = "--config" ] && { CONFIG="${2:?}"; shift 2; }
[ -f "$CONFIG" ] || { echo "config $CONFIG absente — copier .claude/skills/pickup-task/config.example.json" >&2; exit 2; }

REPO=$(jq -r '.repo // empty' "$CONFIG")
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
[ -n "$REPO" ] || { echo "dépôt GitHub indéterminé" >&2; exit 2; }
L_STATUS=$(jq -r '.labels.status // "status:"' "$CONFIG")
L_EPIC=$(jq -r '.labels.epic // "epic:"' "$CONFIG")
L_SIZE=$(jq -r '.labels.size // "size:"' "$CONFIG")
L_PRIO=$(jq -r '.labels.priority // "priority:"' "$CONFIG")
L_WAIT=$(jq -r '.labels.awaitingHuman // "attente-humain"' "$CONFIG")
L_EXCL=$(jq -c '.labels.exclude // []' "$CONFIG")
L_MARK=$(jq -r '.labels.marker // "backlog"' "$CONFIG")
TTL=$(jq -r '.cache.ttlSeconds // 45' "$CONFIG")
HERE="$(cd "$(dirname "$0")" && pwd)"
# Cache dans le git dir COMMUN (pas celui du worktree) : une écriture faite
# depuis n'importe quel checkout invalide la lecture de tous les autres.
GITCOMMON="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$GITCOMMON" ] || GITCOMMON="$(cd "$(git rev-parse --git-common-dir)" && pwd)"
CACHE="$GITCOMMON/pickup-board.json"
STATUSES="ready inProgress inReview blocked done"

valid_status() { case " $STATUSES " in *" $1 "*) return 0 ;; *) echo "statut inconnu '$1' (attendu: $STATUSES)" >&2; return 1 ;; esac; }
invalidate() { rm -f "$CACHE"; }

# --- la projection sur le GitHub Project --------------------------------------
# Le tableau fait foi, la carte suit. On lit l'attribut dans le cache déjà en
# main (aucune lecture réseau de plus), et on avale l'échec : une carte mal
# placée se répare par `project.sh sync`, elle ne fait rien échouer ici.
cached_field() { # cached_field <numéro> <champ>
  [ -f "$CACHE" ] || return 0
  jq -r --argjson n "$1" --arg f "$2" '[.[] | select(.number == $n)] | .[0][$f] // empty' "$CACHE" 2>/dev/null
}
project_place() { # project_place <numéro> <statut> [--awaiting|--free]
  local n="$1" s="${2:-}" mode="${3:-auto}" flag=""
  [ -n "$s" ] && [ -x "$HERE/project.sh" ] || return 0
  case "$mode" in
    --awaiting) flag="--awaiting" ;;
    --free)     flag="" ;;
    *)          [ "$(cached_field "$n" awaitingHuman)" = "true" ] && flag="--awaiting" ;;
  esac
  "$HERE/project.sh" --config "$CONFIG" place "$n" "$s" $flag >/dev/null 2>&1 || true
}

# --- le tableau, en une lecture ------------------------------------------------
# Un seul `gh issue list` porte tout : statut, assignee, dépendances, epic,
# taille, priorité, attente humaine. Cache court, invalidé par toute écriture.
NORMALIZE='
  map(select(.title | test("^[A-Za-z]+[0-9]*-[0-9]+ · ")))
  | map(select([.labels[].name] as $ln | ($excl | map(. as $x | select($ln | index($x))) | length) == 0))
  | map(
      ([.labels[].name]) as $lab |
      ((.body // "") | [scan("deps=([A-Za-z0-9,\\-]*)")] | flatten | .[0] // "") as $deps |
      {
        id: (.title | split(" · ")[0]),
        title: (.title | sub("^[^·]+· "; "")),
        number: .number,
        url: .url,
        order: .number,
        state: .state,
        status: (
          if (.state | ascii_downcase) == "closed" then "done"
          else ([$lab[] | select(startswith($ls)) | ltrimstr($ls)] | .[0] // "ready")
          end),
        epic: ([$lab[] | select(startswith($le)) | ltrimstr($le)] | .[0] // null),
        size: ([$lab[] | select(startswith($lz)) | ltrimstr($lz)] | .[0] // null),
        priority: ([$lab[] | select(startswith($lp)) | ltrimstr($lp) | tonumber?] | .[0] // null),
        awaitingHuman: ($lab | index($lw) != null),
        assignee: ([.assignees[].login] | .[0] // null),
        labels: $lab,
        dependsOn: ($deps | split(",") | map(select(length > 0)))
      })
  | sort_by([(.priority // 5), .order])'

board() { # board [--fresh]
  if [ "${1:-}" != "--fresh" ] && [ -f "$CACHE" ]; then
    AGE=$(( $(date +%s) - $(stat -f %m "$CACHE" 2>/dev/null || stat -c %Y "$CACHE" 2>/dev/null || echo 0) ))
    [ "$AGE" -lt "$TTL" ] && { cat "$CACHE"; return 0; }
  fi
  RAW=$(gh issue list --repo "$REPO" --state all --limit 1000 \
          --json number,title,state,labels,assignees,body,url 2>/dev/null) || {
    echo "gh issue list a échoué (réseau ? auth ?)" >&2; return 1; }
  printf '%s\n' "$RAW" | jq --arg ls "$L_STATUS" --arg le "$L_EPIC" --arg lz "$L_SIZE" \
      --arg lp "$L_PRIO" --arg lw "$L_WAIT" --argjson excl "$L_EXCL" "$NORMALIZE" > "$CACHE" || return 1
  cat "$CACHE"
}

num_of() { # num_of <id> -> numéro d'issue, vide si inconnue
  board | jq -r --arg i "$1" '[.[] | select(.id == $i)] | .[0].number // empty'
}
require_num() {
  local n; n=$(num_of "$1")
  [ -n "$n" ] || { echo "tâche inconnue sur le tableau: $1 — son issue existe-t-elle, titrée « $1 · … » et sans label exclu ? ($0 doctor)" >&2; exit 2; }
  printf '%s' "$n"
}

# --- la file : le calcul du §4, sur le tableau en mémoire ----------------------
QUEUE_JQ='
  (INDEX(.id)) as $by
  | [ .[]
      | select(.status == "ready" or .status == "blocked")
      | . as $t
      | [ $t.dependsOn[]? | {id: ., status: ($by[.].status // "inconnu")} ] as $up
      | ($up | map(select(.status == "inReview")) | map(.id)) as $inreview
      | ($up | map(select(.status != "done" and .status != "inReview"))) as $pending
      | {
          id: $t.id, title: $t.title, epic: $t.epic, size: $t.size, number: $t.number,
          status: $t.status, priority: $t.priority, order: $t.order, url: $t.url,
          upstream: $up,
          verdict: (
            if $t.awaitingHuman then "attente-humain"
            elif ($pending | length) > 0 then "bloquée"
            elif ($inreview | length) > 1 then "bloquée"
            elif ($inreview | length) == 1 then "prenable-stack"
            else "prenable" end),
          stackedOn: (if ($pending | length) == 0 and ($inreview | length) == 1 then $inreview[0] else null end),
          reason: (
            if $t.awaitingHuman then "cadrage en attente de réponse humaine"
            elif ($pending | length) > 0 then "amonts non satisfaits: " + ($pending | map(.id + "(" + .status + ")") | join(", "))
            elif ($inreview | length) > 1 then "≥2 amonts en revue (" + ($inreview | join(", ")) + ") — graphe, pas pile"
            elif ($inreview | length) == 1 then "amont " + $inreview[0] + " en revue — brancher dessus"
            else "amonts satisfaits" end)
        } ]
  | sort_by([(.priority // 5), .order])'

# --- écritures ----------------------------------------------------------------
set_status() { # set_status <numéro> <statut>
  local n="$1" s="$2" add="" rem=""
  for k in ready inProgress inReview blocked; do
    [ "$k" = "$s" ] && add="${L_STATUS}${k}" || rem="${rem:+$rem,}${L_STATUS}${k}"
  done
  if [ "$s" = "done" ]; then
    gh issue edit "$n" --repo "$REPO" --remove-label "${L_STATUS}ready,${L_STATUS}inProgress,${L_STATUS}inReview,${L_STATUS}blocked" >/dev/null 2>&1
    gh issue close "$n" --repo "$REPO" --reason completed >/dev/null 2>&1 || return 1
  else
    gh issue reopen "$n" --repo "$REPO" >/dev/null 2>&1
    gh issue edit "$n" --repo "$REPO" --add-label "$add" --remove-label "$rem" >/dev/null 2>&1 || return 1
  fi
  project_place "$n" "$s"
  invalidate
}

post_comment() { # post_comment <numéro> <kind> <texte>
  local n="$1" kind="$2" text="$3"
  printf '<!-- kind: %s -->\n%s\n' "$kind" "$text" \
    | gh issue comment "$n" --repo "$REPO" --body-file - >/dev/null 2>&1 || return 1
  case "$kind" in
    cadrage-attente)
      gh issue edit "$n" --repo "$REPO" --add-label "$L_WAIT" >/dev/null 2>&1
      project_place "$n" "$(cached_field "$n" status)" --awaiting ;;
    human|cadrage)
      gh issue edit "$n" --repo "$REPO" --remove-label "$L_WAIT" >/dev/null 2>&1
      project_place "$n" "$(cached_field "$n" status)" --free ;;
  esac
  invalidate
}

cmd="${1:-}"; [ $# -gt 0 ] && shift
case "$cmd" in

  bootstrap)
    DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1
    # Les labels qui portent l'état. Le contenu, lui, est déjà dans les issues :
    # il n'y a rien à projeter, rien à synchroniser.
    # séparateur '|' : le préfixe de statut contient déjà ':'
    for l in "${L_STATUS}ready|0E8A16|prenable" \
             "${L_STATUS}inProgress|FBCA04|prise, en cours" \
             "${L_STATUS}inReview|1D76DB|PR ouverte, en attente de merge" \
             "${L_STATUS}blocked|D93F0B|amont non satisfait ou cadrage en attente" \
             "$L_WAIT|B60205|attend une réponse humaine (bloque la file)"; do
      NAME="${l%%|*}"; REST="${l#*|}"; COLOR="${REST%%|*}"; DESC="${REST#*|}"
      if [ "$DRY" -eq 1 ]; then echo "créerait: $NAME ($COLOR) — $DESC"; continue; fi
      gh label create "$NAME" --repo "$REPO" --color "$COLOR" --description "$DESC" --force >/dev/null 2>&1 \
        && echo "label ok: $NAME" || echo "⚠ label $NAME: échec" >&2
    done
    [ "$DRY" -eq 0 ] && invalidate
    echo "bootstrap terminé — le contenu des tâches vit déjà dans les issues."
    echo "Vue kanban : voir 'project.sh bootstrap' (reference/setup.md §3 bis)." ;;

  dep)
    ID="${1:?id requis}"; shift
    OP=""; VAL=""
    case "${1:-}" in
      --set|--add) OP="$1"; VAL="${2:?liste requise, ex: CORE-3,S1-1}" ;;
      "") ;;
      *) echo "usage: dep <id> [--set <a,b> | --add <x>]" >&2; exit 2 ;;
    esac
    N=$(require_num "$ID") || exit 2
    CUR=$(board | jq -r --arg i "$ID" '.[] | select(.id == $i) | .dependsOn | join(",")')
    [ -n "$CUR" ] || CUR_TXT="aucune"; CUR_TXT="${CUR_TXT:-$CUR}"
    [ -z "$OP" ] && { echo "$CUR_TXT"; exit 0; }
    if [ "$OP" = "--add" ]; then
      NEW=$(printf '%s,%s' "$CUR" "$VAL" | tr ',' '\n' | awk 'NF && !seen[$0]++' | paste -sd, -)
    else
      NEW="$VAL"
    fi
    # Le marqueur est réécrit dans le corps ; le reste du corps n'est jamais touché.
    BODY=$(gh issue view "$N" --repo "$REPO" --json body -q .body) || { echo "lecture du corps échouée" >&2; exit 1; }
    STRIPPED=$(printf '%s\n' "$BODY" | grep -v "<!-- ${L_MARK:-backlog}:" | sed -e :a -e '/^\n*$/{$d;N;ba' -e '}')
    printf '%s\n\n<!-- %s: deps=%s -->\n' "$STRIPPED" "${L_MARK:-backlog}" "$NEW" \
      | gh issue edit "$N" --repo "$REPO" --body-file - >/dev/null || { echo "écriture échouée" >&2; exit 1; }
    invalidate
    NEW_TXT="$NEW"; [ -n "$NEW_TXT" ] || NEW_TXT="aucune"
    echo "$ID (#$N) : deps $CUR_TXT → $NEW_TXT" ;;

  project) exec "$HERE/project.sh" --config "$CONFIG" "$@" ;;

  refresh) board --fresh >/dev/null && echo "tableau relu ($(board | jq 'length') tâches)" ;;

  list)
    JSON=0; FILTER="all"
    while [ $# -gt 0 ]; do case "$1" in
      --status) FILTER="${2:?}"; valid_status "$FILTER" || exit 2; shift 2 ;;
      --json) JSON=1; shift ;;
      *) echo "usage: list [--status <s>] [--json]" >&2; exit 2 ;;
    esac; done
    SEL=$(board | jq --arg f "$FILTER" '[.[] | select($f == "all" or .status == $f)]') || exit 1
    if [ "$JSON" -eq 1 ]; then printf '%s\n' "$SEL"; else
      printf '%s\n' "$SEL" | jq -r '.[] | "\(.status)\t#\(.number)\t\(.id)\t[\(.epic // "-")]\t\(.title)"' | column -t -s $'\t'
      printf '%s\n' "$SEL" | jq -r '"— \(length) tâche(s)"'
    fi ;;

  show)
    ID="${1:?id requis}"; shift
    N=$(require_num "$ID") || exit 2
    if [ "${1:-}" = "--json" ]; then board | jq --arg i "$ID" '.[] | select(.id == $i)'; exit 0; fi
    board | jq -r --arg i "$ID" '.[] | select(.id == $i) |
      "\(.id) — \(.title)\n  issue    : #\(.number)  \(.url)\n  epic     : \(.epic // "-")   priorité: \(.priority // "—")\n  statut   : \(.status)\n  assignee : \(.assignee // "—")\n  amonts   : \(if (.dependsOn | length) == 0 then "aucun" else (.dependsOn | join(", ")) end)"'
    echo "  --- description (issue #$N) ---"
    gh issue view "$N" --repo "$REPO" --json body -q .body | sed 's/^/  /'
    echo "  --- fil ---"
    gh issue view "$N" --repo "$REPO" --json comments -q '
      if (.comments | length) == 0 then "  (vide)"
      else (.comments[] |
        "  [\(.createdAt)] \((.body | capture("<!-- kind: (?<k>[a-z-]+) -->").k) // "note") (\(.author.login)) — " +
        ((.body | sub("<!-- kind: [a-z-]+ -->\n?"; "")) | split("\n")[0:6] | join("\n    ")))
      end' 2>/dev/null || echo "  (fil illisible)" ;;

  deps)
    ID="${1:?id requis}"
    require_num "$ID" >/dev/null || exit 2
    board | jq -r --arg i "$ID" '
      (INDEX(.id)) as $by |
      "amont (bloque \($i)) :", ([$by[$i].dependsOn[]? | "  \(.) — \($by[.].status // "inconnu") (#\($by[.].number // "?"))"] | if length == 0 then ["  aucun"] else . end | .[]),
      "aval (bloqué par \($i)) :", ([.[] | select(.dependsOn | index($i)) | "  \(.id) — \(.status) (#\(.number))"] | if length == 0 then ["  aucun"] else . end | .[])' ;;

  queue)
    JSON=0; ALL=0
    while [ $# -gt 0 ]; do case "$1" in
      --json) JSON=1; shift ;; --all) ALL=1; shift ;;
      *) echo "usage: queue [--all] [--json]" >&2; exit 2 ;;
    esac; done
    Q=$(board | jq "$QUEUE_JQ") || exit 1
    [ "$ALL" -eq 0 ] && Q=$(printf '%s\n' "$Q" | jq '[.[] | select(.verdict != "bloquée")] + [.[] | select(.verdict == "bloquée")]')
    if [ "$JSON" -eq 1 ]; then printf '%s\n' "$Q"; else
      printf '%s\n' "$Q" | jq -r '.[] | "\(.verdict)\t#\(.number)\t\(.id)\t[\(.epic // "-")]\t\(.title)\t\(.reason)"' | column -t -s $'\t'
      printf '%s\n' "$Q" | jq -r '"— \([.[] | select(.verdict == "prenable" or .verdict == "prenable-stack")] | length) prenable(s), \([.[] | select(.verdict == "attente-humain")] | length) en attente humaine, \([.[] | select(.verdict == "bloquée")] | length) bloquée(s)"'
    fi ;;

  claim)
    ID="${1:?id requis}"; shift
    RESUME=0; [ "${1:-}" = "--resume" ] && RESUME=1
    N=$(require_num "$ID") || exit 2
    ME=$(gh api user -q .login 2>/dev/null) || { echo "gh api user a échoué" >&2; exit 1; }
    CUR=$(board --fresh | jq -r --arg i "$ID" '.[] | select(.id == $i) | .status')
    OWNER=$(board | jq -r --arg i "$ID" '.[] | select(.id == $i) | .assignee // ""')
    case "$CUR" in
      ready|blocked) ;;
      inProgress)
        { [ "$RESUME" -eq 1 ] && [ "$OWNER" = "$ME" ]; } || { echo "déjà en cours (assignee: ${OWNER:-—}) — --resume si c'est bien une reprise" >&2; exit 1; } ;;
      *) echo "claim refusé : $ID est '$CUR', pas ready/blocked" >&2; exit 1 ;;
    esac
    gh issue edit "$N" --repo "$REPO" --add-assignee "$ME" >/dev/null 2>&1 || { echo "assignation échouée" >&2; exit 1; }
    set_status "$N" inProgress || { echo "passage en inProgress échoué" >&2; exit 1; }
    post_comment "$N" pickup "claim depuis \`$CUR\` par @$ME"
    # relecture : le claim est le verrou, on vérifie qu'il a bien pris
    board --fresh | jq -r --arg i "$ID" --arg me "$ME" '.[] | select(.id == $i) |
      if .status == "inProgress" and .assignee == $me
      then "claimé: \(.id) — \(.title) [#\(.number), \(.status), \(.assignee)]"
      else "⚠ claim non confirmé: \(.id) est \(.status), assignee \(.assignee // "—") — autre session ?" end' ;;

  status)
    ID="${1:?id requis}"; NEW="${2:?statut requis}"; shift 2
    MSG=""; [ "${1:-}" = "-m" ] && { MSG="${2:-}"; shift 2; }
    N=$(require_num "$ID") || exit 2
    valid_status "$NEW" || exit 2
    CUR=$(board --fresh | jq -r --arg i "$ID" '.[] | select(.id == $i) | .status')
    [ "$CUR" = "$NEW" ] && { echo "$ID déjà '$NEW' — rien à écrire"; exit 0; }
    set_status "$N" "$NEW" || { echo "transition échouée" >&2; exit 1; }
    [ "$NEW" = "ready" ] && { ME=$(gh api user -q .login 2>/dev/null); [ -n "$ME" ] && gh issue edit "$N" --repo "$REPO" --remove-assignee "$ME" >/dev/null 2>&1; invalidate; }
    post_comment "$N" status "\`$CUR\` → \`$NEW\`${MSG:+ — $MSG}"
    echo "$ID (#$N) : $CUR → $NEW" ;;

  branch)
    ID="${1:?id requis}"; B="${2:?branche requise}"
    N=$(require_num "$ID") || exit 2
    post_comment "$N" branch "branche \`$B\`" && echo "$ID (#$N) : branche $B" ;;

  pr)
    ID="${1:?id requis}"; U="${2:?url requise}"
    N=$(require_num "$ID") || exit 2
    post_comment "$N" pr "PR $U" && echo "$ID (#$N) : PR $U" ;;

  comment)
    ID="${1:?id requis}"; shift
    KIND="note"; TEXT=""
    while [ $# -gt 0 ]; do case "$1" in
      -m) TEXT="${2:?}"; shift 2 ;;
      -)  TEXT="$(cat)"; shift ;;
      --kind) KIND="${2:?}"; shift 2 ;;
      --human) KIND="human"; shift ;;
      *) echo "usage: comment <id> (-m <texte> | -) [--kind <k>|--human]" >&2; exit 2 ;;
    esac; done
    N=$(require_num "$ID") || exit 2
    [ -n "$TEXT" ] || { echo "texte vide" >&2; exit 2; }
    post_comment "$N" "$KIND" "$TEXT" && echo "$ID (#$N) : entrée '$KIND' ajoutée" ;;

  log)
    ID="${1:?id requis}"
    N=$(require_num "$ID") || exit 2
    gh issue view "$N" --repo "$REPO" --json comments -q '
      if (.comments | length) == 0 then "(fil vide)"
      else (.comments[] |
        "[\(.createdAt)] \((.body | capture("<!-- kind: (?<k>[a-z-]+) -->").k) // "note") (\(.author.login))\n" +
        (.body | sub("<!-- kind: [a-z-]+ -->\n?"; "")) + "\n")
      end' ;;

  num) ID="${1:?id requis}"; require_num "$ID" && echo ;;

  doctor)
    FAIL=0
    B=$(board --fresh) || exit 1
    NB=$(printf '%s\n' "$B" | jq 'length')
    DUP=$(printf '%s\n' "$B" | jq -r '[.[].id] | group_by(.) | map(select(length > 1) | .[0]) | join(", ")')
    [ -n "$DUP" ] && { echo "✗ ids en double (deux issues pour une tâche): $DUP"; FAIL=1; }
    UNKNOWN=$(printf '%s\n' "$B" | jq -r '(map(.id)) as $ids | .[] | . as $t | .dependsOn[] | select(. as $d | ($ids | index($d)) == null) | "\($t.id) → \(.)"')
    [ -n "$UNKNOWN" ] && { echo "✗ dépendances vers des tâches inconnues du tableau:"; echo "$UNKNOWN" | sed 's/^/    /'; FAIL=1; }
    CYCLE=$(printf '%s\n' "$B" | jq -r '(INDEX(.id)) as $by | [.[] | . as $t | select([$by[$t.dependsOn[]?].dependsOn[]?] | index($t.id)) | .id] | join(", ")')
    [ -n "$CYCLE" ] && { echo "✗ cycle de dépendances (aller-retour direct): $CYCLE"; FAIL=1; }
    NOSTATUS=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select(.state != "CLOSED") | select([.labels[] | select(startswith($ls))] | length == 0) | .id] | join(", ")')
    [ -n "$NOSTATUS" ] && { echo "⚠ ouvertes sans label de statut (lues comme 'ready'): $NOSTATUS"; }
    MANYST=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select([.labels[] | select(startswith($ls))] | length > 1) | .id] | join(", ")')
    [ -n "$MANYST" ] && { echo "✗ plusieurs labels de statut: $MANYST"; FAIL=1; }
    CLOSEDST=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select(.state == "CLOSED") | select([.labels[] | select(startswith($ls))] | length > 0) | .id] | join(", ")')
    [ -n "$CLOSEDST" ] && echo "⚠ fermées mais portant encore un label de statut: $CLOSEDST"
    MANY=$(printf '%s\n' "$B" | jq -r '[.[] | select(.status == "inProgress")] | map(.id) | join(", ")')
    case "$MANY" in *,*) echo "⚠ plusieurs tâches 'inProgress' ($MANY) — normal si plusieurs agents travaillent en parallèle (un worktree chacun, cf. worktree.sh list) ; suspect sinon";; esac
    # Les issues ouvertes que le tableau ne voit pas : soit c'est voulu (epic, doc),
    # soit il manque le préfixe « <ID> · » au titre et la tâche est invisible.
    ORPHAN=$(gh issue list --repo "$REPO" --state open --limit 1000 --json number,title,labels 2>/dev/null \
      | jq -r --argjson excl "$L_EXCL" '[.[]
          | select(.title | test("^[A-Za-z]+[0-9]*-[0-9]+ · ") | not)
          | select([.labels[].name] as $ln | ($excl | map(. as $x | select($ln | index($x))) | length) == 0)
          | "#\(.number) \(.title)"] | .[]')
    [ -n "$ORPHAN" ] && { echo "⚠ issues ouvertes hors tableau (titre sans « <ID> · », ni epic ni doc) :"; echo "$ORPHAN" | sed 's/^/    /'; }
    # La projection n'est jamais bloquante : sa dérive se signale, elle se répare
    # par `project.sh sync` et ne rend pas le tableau incohérent.
    if [ -x "$HERE/project.sh" ]; then
      PDRIFT=$("$HERE/project.sh" --config "$CONFIG" sync --json 2>/dev/null | jq 'length' 2>/dev/null)
      case "${PDRIFT:-}" in
        ''|0) ;;
        *) echo "⚠ $PDRIFT carte(s) du GitHub Project en dérive — 'board.sh project sync'" ;;
      esac
    fi
    [ "$FAIL" -eq 0 ] && echo "doctor OK — $NB tâches sur le tableau"
    exit "$FAIL" ;;

  ""|-h|--help|help)
    sed -n '2,34p' "$0" | sed 's/^# \{0,1\}//' ;;

  *) echo "commande inconnue: $cmd (voir: $0 --help)" >&2; exit 2 ;;
esac
