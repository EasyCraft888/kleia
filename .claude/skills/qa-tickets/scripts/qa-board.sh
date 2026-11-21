#!/usr/bin/env bash
# Les tickets de test QA : seul point d'écriture GitHub de qa-tickets et qa-run.
#
#   qa-board.sh bootstrap                         labels qa:* + issue de suivi (idempotent)
#   qa-board.sh sha get                           le dernier commit traité (vide si aucun)
#   qa-board.sh sha set <sha> [--ref <ref>]       le réécrit dans l'issue de suivi
#   qa-board.sh sync-note                         commentaire (stdin) sur l'issue de suivi
#   qa-board.sh list                              les tickets : [{number,path,sha,state,result,title,url}]
#   qa-board.sh find <path>                       numéro du ticket d'un .feature, ou vide
#   qa-board.sh create <path> <titre>             crée le ticket (corps sur stdin)
#   qa-board.sh update <n> [--title <titre>]      remplace le corps (stdin), rouvre, remet qa:todo
#   qa-board.sh comment <n>                       commentaire (stdin) sur un ticket
#   qa-board.sh close <n> -m <msg>                commentaire + fermeture « not planned »
#   qa-board.sh start <n>                         carte en « In progress » avant l'exécution
#   qa-board.sh release <n>                       carte rendue à la colonne de son résultat
#   qa-board.sh result <n> passed|failed          rapport d'exécution (stdin) + label de résultat
#   qa-board.sh queue [--failed]                  les tickets ouverts à exécuter (qa:todo | qa:failed)
#   qa-board.sh project-sync                      replace chaque carte QA dans sa colonne
#
# Un ticket de test est une issue portant `qa:test`, dont le corps commence par
# le marqueur `<!-- qa-feature path=<chemin> sha=<sha> -->` — le chemin est sa
# clé naturelle, le titre peut changer. Le dernier commit traité vit dans le
# corps de l'unique issue `qa:sync` : `<!-- qa-sync sha=<sha> ref=<ref> at=<date> -->`.
# Toute écriture sur un numéro vérifie d'abord le label `qa:test` : ce script
# ne touche jamais une issue du backlog.
#
# La colonne du GitHub Project suit le résultat (`.project.qaColumns` de
# board.json : qa:todo, qa:passed, qa:failed, closed) : chaque écriture replace
# la carte en best-effort via project.sh, et `project-sync` répare la dérive.
# `start` met la carte en « In progress » le temps qu'un qa-run joue le
# ticket, sans label : `result` ou `release` la replacent.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq requis" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh requis" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
REPO=$(jq -r '.repo // empty' "$CONFIG" 2>/dev/null)
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
[ -n "$REPO" ] || { echo "dépôt GitHub indéterminé" >&2; exit 2; }

L_TEST="qa:test"; L_SYNC="qa:sync"
L_TODO="qa:todo"; L_PASSED="qa:passed"; L_FAILED="qa:failed"
SYNC_TITLE="QA · Synchronisation des tickets de test"
SYNC_BODY='<!-- qa-sync sha= ref= at= -->
Issue de suivi du skill `qa-tickets` : le marqueur ci-dessus porte le dernier
commit jusqu’auquel les tickets de test (`qa:test`) ont été générés. Chaque
synchronisation ajoute un commentaire. Ne pas fermer, ne pas éditer à la main.'

PROJECT_SH=".claude/skills/pickup-task/scripts/project.sh"

die() { echo "$*" >&2; exit 1; }
stdin_file() { local f; f=$(mktemp); cat > "$f"; [ -s "$f" ] || { rm -f "$f"; die "corps vide sur stdin"; }; echo "$f"; }

sync_issue() { # numéro de l'issue de suivi, vide si absente
  gh issue list --repo "$REPO" --label "$L_SYNC" --state all --limit 5 --json number \
    -q '.[0].number // empty'
}

guard_test() { # guard_test <n> : refuse toute issue sans qa:test
  local n="$1" labels
  [[ "$n" =~ ^[0-9]+$ ]] || die "numéro d'issue invalide: $n"
  labels=$(gh issue view "$n" --repo "$REPO" --json labels -q '[.labels[].name] | join(",")') \
    || die "issue #$n illisible"
  case ",$labels," in *",$L_TEST,"*) ;; *) die "#$n ne porte pas $L_TEST — refus" ;; esac
  echo "$labels"
}

set_result() { # set_result <n> <labels actuels> <label voulu>
  local n="$1" current="$2" want="$3" rem=()
  for l in "$L_TODO" "$L_PASSED" "$L_FAILED"; do
    [ "$l" = "$want" ] && continue
    case ",$current," in *",$l,"*) rem+=(--remove-label "$l") ;; esac
  done
  gh issue edit "$n" --repo "$REPO" --add-label "$want" ${rem[@]+"${rem[@]}"} >/dev/null
}

place_card() { # place_card <n> <qa:todo|running|qa:passed|qa:failed|closed> — best-effort
  local n="$1" col
  col=$(jq -r --arg k "$2" '.project.qaColumns[$k] // empty' "$CONFIG" 2>/dev/null)
  [ -n "$col" ] || return 0
  bash "$PROJECT_SH" --config "$CONFIG" column "$n" "$col" >/dev/null \
    || echo "⚠ carte #$n non placée en '$col' — 'qa-board.sh project-sync'" >&2
}

cmd_bootstrap() {
  gh label create "$L_TEST"   --repo "$REPO" --color 5319e7 --description "Ticket de test QA (généré depuis un .feature)" --force >/dev/null
  gh label create "$L_SYNC"   --repo "$REPO" --color 5319e7 --description "Suivi de la génération des tickets QA" --force >/dev/null
  gh label create "$L_TODO"   --repo "$REPO" --color fbca04 --description "Test QA à exécuter" --force >/dev/null
  gh label create "$L_PASSED" --repo "$REPO" --color 0e8a16 --description "Test QA passé" --force >/dev/null
  gh label create "$L_FAILED" --repo "$REPO" --color d73a4a --description "Test QA en échec" --force >/dev/null
  local n; n=$(sync_issue)
  if [ -z "$n" ]; then
    local url
    url=$(gh issue create --repo "$REPO" --title "$SYNC_TITLE" --label "$L_SYNC" --body "$SYNC_BODY") \
      || die "création de l'issue de suivi impossible"
    n="${url##*/}"
    gh issue pin "$n" --repo "$REPO" >/dev/null 2>&1 || true
    echo "issue de suivi créée: #$n"
  else
    echo "issue de suivi: #$n"
  fi
}

cmd_sha() {
  local n; n=$(sync_issue); [ -n "$n" ] || die "issue de suivi absente — lancer bootstrap"
  case "${1:-}" in
    get)
      gh issue view "$n" --repo "$REPO" --json body \
        -q '(.body | capture("<!-- qa-sync sha=(?<s>[0-9a-f]*)") | .s) // ""' ;;
    set)
      local sha="${2:-}" ref="main" f
      [[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "sha complet attendu (40 hex): $sha"
      [ "${3:-}" = "--ref" ] && ref="${4:?}"
      f=$(mktemp)
      gh issue view "$n" --repo "$REPO" --json body -q .body \
        | sed -E "s|<!-- qa-sync [^>]*-->|<!-- qa-sync sha=$sha ref=$ref at=$(date -u +%Y-%m-%dT%H:%M:%SZ) -->|" > "$f"
      grep -q "qa-sync sha=$sha" "$f" || { rm -f "$f"; die "marqueur qa-sync introuvable dans #$n"; }
      gh issue edit "$n" --repo "$REPO" --body-file "$f" >/dev/null; rm -f "$f"
      echo "sha=$sha" ;;
    *) die "usage: sha get | sha set <sha> [--ref <ref>]" ;;
  esac
}

cmd_list() {
  gh issue list --repo "$REPO" --label "$L_TEST" --state all --limit 1000 \
    --json number,title,state,labels,body,url \
  | jq '[.[] | {
      number, title, state, url,
      path: (((.body // "") | capture("<!-- qa-feature path=(?<p>[^ ]+)") | .p) // null),
      sha:  (((.body // "") | capture("<!-- qa-feature path=[^ ]+ sha=(?<s>[0-9a-f]+)") | .s) // null),
      result: ([.labels[].name | select(. == "qa:todo" or . == "qa:passed" or . == "qa:failed")] | .[0] // null)
    }] | sort_by(.path)'
}

cmd_find() {
  local p="${1:?chemin requis}"
  cmd_list | jq -r --arg p "$p" '[.[] | select(.path == $p)] | .[0].number // empty'
}

cmd_create() {
  local p="${1:?chemin requis}" title="${2:?titre requis}" f existing url
  existing=$(cmd_find "$p"); [ -z "$existing" ] || die "ticket déjà présent pour $p: #$existing (utiliser update)"
  f=$(stdin_file) || exit 1
  head -1 "$f" | grep -q "<!-- qa-feature path=$p " || { rm -f "$f"; die "le corps doit commencer par le marqueur qa-feature de $p"; }
  url=$(gh issue create --repo "$REPO" --title "$title" --label "$L_TEST" --label "$L_TODO" --body-file "$f") \
    || { rm -f "$f"; die "création impossible"; }
  rm -f "$f"; place_card "${url##*/}" "$L_TODO"; echo "$url"
}

cmd_update() {
  local n="${1:?numéro requis}" labels f state; shift
  labels=$(guard_test "$n") || exit 1
  f=$(stdin_file) || exit 1
  head -1 "$f" | grep -q "<!-- qa-feature path=" || { rm -f "$f"; die "le corps doit commencer par le marqueur qa-feature"; }
  if [ "${1:-}" = "--title" ]; then
    gh issue edit "$n" --repo "$REPO" --body-file "$f" --title "${2:?}" >/dev/null
  else
    gh issue edit "$n" --repo "$REPO" --body-file "$f" >/dev/null
  fi
  rm -f "$f"
  state=$(gh issue view "$n" --repo "$REPO" --json state -q .state)
  [ "$state" = "CLOSED" ] && gh issue reopen "$n" --repo "$REPO" >/dev/null
  set_result "$n" "$labels" "$L_TODO"
  place_card "$n" "$L_TODO"
  echo "#$n mis à jour"
}

cmd_comment() {
  local n="${1:?numéro requis}" f
  guard_test "$n" >/dev/null || exit 1
  f=$(stdin_file) || exit 1; gh issue comment "$n" --repo "$REPO" --body-file "$f" >/dev/null; rm -f "$f"
}

cmd_close() {
  local n="${1:?numéro requis}"
  [ "${2:-}" = "-m" ] || die "usage: close <n> -m <msg>"
  guard_test "$n" >/dev/null || exit 1
  gh issue close "$n" --repo "$REPO" --reason "not planned" --comment "${3:?message requis}" >/dev/null
  place_card "$n" closed
  echo "#$n fermé"
}

cmd_start() { # la carte passe « In progress » avant qu'un qa-run ne joue le ticket
  local n="${1:?numéro requis}" state
  guard_test "$n" >/dev/null || exit 1
  state=$(gh issue view "$n" --repo "$REPO" --json state -q .state)
  [ "$state" = "OPEN" ] || die "#$n est fermé — refus"
  place_card "$n" running
  echo "#$n → In progress"
}

cmd_release() { # run sans verdict : la carte retrouve la colonne de son résultat
  local n="${1:?numéro requis}" labels want="$L_TODO"
  labels=$(guard_test "$n") || exit 1
  for l in "$L_PASSED" "$L_FAILED"; do
    case ",$labels," in *",$l,"*) want="$l" ;; esac
  done
  place_card "$n" "$want"
  echo "#$n → $want"
}

cmd_result() {
  local n="${1:?numéro requis}" r="${2:-}" labels f want
  case "$r" in passed) want="$L_PASSED" ;; failed) want="$L_FAILED" ;; *) die "résultat: passed|failed" ;; esac
  labels=$(guard_test "$n") || exit 1
  f=$(stdin_file) || exit 1; gh issue comment "$n" --repo "$REPO" --body-file "$f" >/dev/null; rm -f "$f"
  set_result "$n" "$labels" "$want"
  place_card "$n" "$want"
  echo "#$n → $want"
}

cmd_queue() {
  local want="qa:todo"; [ "${1:-}" = "--failed" ] && want="qa:failed"
  cmd_list | jq --arg w "$want" '[.[] | select(.state == "OPEN" and .result == $w)]'
}

cmd_project_sync() { # la colonne de chaque ticket, recalculée depuis ses labels
  local n key col fail=0
  while IFS=$'\t' read -r n key; do
    col=$(jq -r --arg k "$key" '.project.qaColumns[$k] // empty' "$CONFIG")
    [ -n "$col" ] || continue
    bash "$PROJECT_SH" --config "$CONFIG" column "$n" "$col" || fail=$((fail+1))
  done < <(cmd_list | jq -r '.[] | [.number,
    (if .state == "CLOSED" then "closed" else (.result // "qa:todo") end)] | @tsv')
  [ "$fail" -eq 0 ] && echo "cartes QA à jour" || die "$fail carte(s) non placée(s)"
}

cmd_sync_note() {
  local n f; n=$(sync_issue); [ -n "$n" ] || die "issue de suivi absente — lancer bootstrap"
  f=$(stdin_file) || exit 1; gh issue comment "$n" --repo "$REPO" --body-file "$f" >/dev/null; rm -f "$f"
}

case "${1:-}" in
  bootstrap) shift; cmd_bootstrap "$@" ;;
  sha)       shift; cmd_sha "$@" ;;
  sync-note) shift; cmd_sync_note "$@" ;;
  list)      shift; cmd_list "$@" ;;
  find)      shift; cmd_find "$@" ;;
  create)    shift; cmd_create "$@" ;;
  update)    shift; cmd_update "$@" ;;
  comment)   shift; cmd_comment "$@" ;;
  close)     shift; cmd_close "$@" ;;
  start)     shift; cmd_start "$@" ;;
  release)   shift; cmd_release "$@" ;;
  result)    shift; cmd_result "$@" ;;
  queue)     shift; cmd_queue "$@" ;;
  project-sync) shift; cmd_project_sync "$@" ;;
  *) sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
