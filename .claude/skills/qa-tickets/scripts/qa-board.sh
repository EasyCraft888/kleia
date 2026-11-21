#!/usr/bin/env bash
# QA test tickets: the only GitHub write point of qa-tickets and qa-run.
#
#   qa-board.sh bootstrap                         qa:* labels + tracking issue (idempotent)
#   qa-board.sh sha get                           the last processed commit (empty if none)
#   qa-board.sh sha set <sha> [--ref <ref>]       rewrites it in the tracking issue
#   qa-board.sh sync-note                         comment (stdin) on the tracking issue
#   qa-board.sh list                              the tickets: [{number,path,sha,state,result,title,url}]
#   qa-board.sh find <path>                       ticket number of a .feature, or empty
#   qa-board.sh create <path> <title>             creates the ticket (body on stdin)
#   qa-board.sh update <n> [--title <title>]      replaces the body (stdin), reopens, resets qa:todo
#   qa-board.sh comment <n>                       comment (stdin) on a ticket
#   qa-board.sh close <n> -m <msg>                comment + close as "not planned"
#   qa-board.sh start <n>                         card to "In progress" before execution
#   qa-board.sh release <n>                       card returned to its result's column
#   qa-board.sh result <n> passed|failed          run report (stdin) + result label
#   qa-board.sh queue [--failed]                  open tickets to run (qa:todo | qa:failed)
#   qa-board.sh project-sync                      puts each QA card back in its column
#
# A test ticket is an issue labelled `qa:test`, whose body starts with the
# marker `<!-- qa-feature path=<path> sha=<sha> -->` — the path is its natural
# key, the title may change. The last processed commit lives in the body of
# the single `qa:sync` issue: `<!-- qa-sync sha=<sha> ref=<ref> at=<date> -->`.
# Every write on a number first checks the `qa:test` label: this script never
# touches a backlog issue.
#
# The GitHub Project column follows the result (`.project.qaColumns` of
# board.json: qa:todo, qa:passed, qa:failed, closed): every write puts the
# card back best-effort through project.sh, and `project-sync` repairs drift.
# `start` moves the card to "In progress" while a qa-run plays the ticket,
# without a label: `result` or `release` put it back.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq required" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh required" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
REPO=$(jq -r '.repo // empty' "$CONFIG" 2>/dev/null)
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
[ -n "$REPO" ] || { echo "GitHub repository undetermined" >&2; exit 2; }

L_TEST="qa:test"; L_SYNC="qa:sync"
L_TODO="qa:todo"; L_PASSED="qa:passed"; L_FAILED="qa:failed"
SYNC_TITLE="QA · Test ticket synchronisation"
SYNC_BODY='<!-- qa-sync sha= ref= at= -->
Tracking issue of the `qa-tickets` skill: the marker above holds the last
commit up to which the test tickets (`qa:test`) were generated. Each
synchronisation adds a comment. Do not close, do not edit by hand.'

PROJECT_SH=".claude/skills/pickup-task/scripts/project.sh"

die() { echo "$*" >&2; exit 1; }
stdin_file() { local f; f=$(mktemp); cat > "$f"; [ -s "$f" ] || { rm -f "$f"; die "empty body on stdin"; }; echo "$f"; }

sync_issue() { # tracking issue number, empty if missing
  gh issue list --repo "$REPO" --label "$L_SYNC" --state all --limit 5 --json number \
    -q '.[0].number // empty'
}

guard_test() { # guard_test <n>: refuses any issue without qa:test
  local n="$1" labels
  [[ "$n" =~ ^[0-9]+$ ]] || die "invalid issue number: $n"
  labels=$(gh issue view "$n" --repo "$REPO" --json labels -q '[.labels[].name] | join(",")') \
    || die "issue #$n unreadable"
  case ",$labels," in *",$L_TEST,"*) ;; *) die "#$n does not carry $L_TEST — refused" ;; esac
  echo "$labels"
}

set_result() { # set_result <n> <current labels> <wanted label>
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
    || echo "⚠ card #$n not placed in '$col' — 'qa-board.sh project-sync'" >&2
}

cmd_bootstrap() {
  gh label create "$L_TEST"   --repo "$REPO" --color 5319e7 --description "QA test ticket (generated from a .feature)" --force >/dev/null
  gh label create "$L_SYNC"   --repo "$REPO" --color 5319e7 --description "Tracking of QA ticket generation" --force >/dev/null
  gh label create "$L_TODO"   --repo "$REPO" --color fbca04 --description "QA test to run" --force >/dev/null
  gh label create "$L_PASSED" --repo "$REPO" --color 0e8a16 --description "QA test passed" --force >/dev/null
  gh label create "$L_FAILED" --repo "$REPO" --color d73a4a --description "QA test failed" --force >/dev/null
  local n; n=$(sync_issue)
  if [ -z "$n" ]; then
    local url
    url=$(gh issue create --repo "$REPO" --title "$SYNC_TITLE" --label "$L_SYNC" --body "$SYNC_BODY") \
      || die "cannot create the tracking issue"
    n="${url##*/}"
    gh issue pin "$n" --repo "$REPO" >/dev/null 2>&1 || true
    echo "tracking issue created: #$n"
  else
    echo "tracking issue: #$n"
  fi
}

cmd_sha() {
  local n; n=$(sync_issue); [ -n "$n" ] || die "tracking issue missing — run bootstrap"
  case "${1:-}" in
    get)
      gh issue view "$n" --repo "$REPO" --json body \
        -q '(.body | capture("<!-- qa-sync sha=(?<s>[0-9a-f]*)") | .s) // ""' ;;
    set)
      local sha="${2:-}" ref="main" f
      [[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "full sha expected (40 hex): $sha"
      [ "${3:-}" = "--ref" ] && ref="${4:?}"
      f=$(mktemp)
      gh issue view "$n" --repo "$REPO" --json body -q .body \
        | sed -E "s|<!-- qa-sync [^>]*-->|<!-- qa-sync sha=$sha ref=$ref at=$(date -u +%Y-%m-%dT%H:%M:%SZ) -->|" > "$f"
      grep -q "qa-sync sha=$sha" "$f" || { rm -f "$f"; die "qa-sync marker not found in #$n"; }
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
  local p="${1:?path required}"
  cmd_list | jq -r --arg p "$p" '[.[] | select(.path == $p)] | .[0].number // empty'
}

cmd_create() {
  local p="${1:?path required}" title="${2:?title required}" f existing url
  existing=$(cmd_find "$p"); [ -z "$existing" ] || die "ticket already exists for $p: #$existing (use update)"
  f=$(stdin_file) || exit 1
  head -1 "$f" | grep -q "<!-- qa-feature path=$p " || { rm -f "$f"; die "the body must start with the qa-feature marker of $p"; }
  url=$(gh issue create --repo "$REPO" --title "$title" --label "$L_TEST" --label "$L_TODO" --body-file "$f") \
    || { rm -f "$f"; die "creation failed"; }
  rm -f "$f"; place_card "${url##*/}" "$L_TODO"; echo "$url"
}

cmd_update() {
  local n="${1:?number required}" labels f state; shift
  labels=$(guard_test "$n") || exit 1
  f=$(stdin_file) || exit 1
  head -1 "$f" | grep -q "<!-- qa-feature path=" || { rm -f "$f"; die "the body must start with the qa-feature marker"; }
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
  echo "#$n updated"
}

cmd_comment() {
  local n="${1:?number required}" f
  guard_test "$n" >/dev/null || exit 1
  f=$(stdin_file) || exit 1; gh issue comment "$n" --repo "$REPO" --body-file "$f" >/dev/null; rm -f "$f"
}

cmd_close() {
  local n="${1:?number required}"
  [ "${2:-}" = "-m" ] || die "usage: close <n> -m <msg>"
  guard_test "$n" >/dev/null || exit 1
  gh issue close "$n" --repo "$REPO" --reason "not planned" --comment "${3:?message required}" >/dev/null
  place_card "$n" closed
  echo "#$n closed"
}

cmd_start() { # the card moves to "In progress" before a qa-run plays the ticket
  local n="${1:?number required}" state
  guard_test "$n" >/dev/null || exit 1
  state=$(gh issue view "$n" --repo "$REPO" --json state -q .state)
  [ "$state" = "OPEN" ] || die "#$n is closed — refused"
  place_card "$n" running
  echo "#$n → In progress"
}

cmd_release() { # run without verdict: the card returns to its result's column
  local n="${1:?number required}" labels want="$L_TODO"
  labels=$(guard_test "$n") || exit 1
  for l in "$L_PASSED" "$L_FAILED"; do
    case ",$labels," in *",$l,"*) want="$l" ;; esac
  done
  place_card "$n" "$want"
  echo "#$n → $want"
}

cmd_result() {
  local n="${1:?number required}" r="${2:-}" labels f want
  case "$r" in passed) want="$L_PASSED" ;; failed) want="$L_FAILED" ;; *) die "result: passed|failed" ;; esac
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

cmd_project_sync() { # each ticket's column, recomputed from its labels
  local n key col fail=0
  while IFS=$'\t' read -r n key; do
    col=$(jq -r --arg k "$key" '.project.qaColumns[$k] // empty' "$CONFIG")
    [ -n "$col" ] || continue
    bash "$PROJECT_SH" --config "$CONFIG" column "$n" "$col" || fail=$((fail+1))
  done < <(cmd_list | jq -r '.[] | [.number,
    (if .state == "CLOSED" then "closed" else (.result // "qa:todo") end)] | @tsv')
  [ "$fail" -eq 0 ] && echo "QA cards up to date" || die "$fail card(s) not placed"
}

cmd_sync_note() {
  local n f; n=$(sync_issue); [ -n "$n" ] || die "tracking issue missing — run bootstrap"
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
