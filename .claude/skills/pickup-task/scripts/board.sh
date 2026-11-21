#!/usr/bin/env bash
# The board: reads and writes task state, on GitHub issues.
#
#   board.sh bootstrap [--dry-run]               creates the state labels on the repo
#   board.sh list [--status <s>] [--json]        every task, or those with one status
#   board.sh show <id> [--json]                  meta + description + thread
#   board.sh deps <id>                           upstreams and downstreams, with their status
#   board.sh queue [--all] [--json]              THE QUEUE: computed verdict per task (§4)
#   board.sh claim <id> [--resume]               ready|blocked -> inProgress + assignee
#   board.sh status <id> <status> [-m txt]       explicit transition
#   board.sh branch <id> <branch>                records the branch in the thread
#   board.sh pr <id> <url>                       records the PR in the thread
#   board.sh comment <id> (-m txt | -) [--kind <k>|--human]   adds an entry to the thread
#   board.sh log <id>                            the task's thread
#   board.sh num <id>                            the issue number (for `Closes #N`)
#   board.sh dep <id> [--set a,b | --add x]      reads dependencies; writes the body marker
#                                                only when .dependencies is "marker"
#   board.sh project <subcommand>                the projection onto the GitHub Project
#   board.sh doctor                              internal consistency of the board
#
# Canonical statuses: ready | inProgress | inReview | blocked | done
#   ready/inProgress/inReview/blocked = label `status:<status>` on an open issue
#   done                              = closed issue (no status label)
# Thread kinds used by the skills: pickup, branch, framing, framing-pending,
# human, pr, reconcile, note. `framing-pending` sets the `awaiting-human` label,
# `human` removes it — that label is what the queue computation reads.
#
# The GitHub Project (v2) is a PROJECTION: every write from here moves the
# card (best-effort — a broken projection never breaks a transition), and
# `project.sh sync` repairs drift. Nothing reads it back to decide.
#
# The GitHub repo is the ONLY source of truth: no markdown backlog, no state
# file. A task is an issue whose title starts with "[<ID>] " (the repo's backlog
# convention, e.g. "[E7-5] Model selector") or "<ID> · ", and that carries no
# label from `labels.exclude` (epics and docs are not tasks).
# Dependencies are the issue's GitHub `blockedBy` relationships, plus the ids of
# an optional `deps=<ids>` marker in the body. An upstream that is not a task
# of the board shows as "#<number>" and blocks.
# The epic is the `epic:<x>` label, or else the label matching
# `labels.epicPattern` (e.g. "E7").
set -uo pipefail
# Move to the root of the checkout that holds THIS script, never the current
# directory: commands run from the main checkout as well as from a task's
# worktree (SKILL §7).
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "not a git repository: $ROOT" >&2; exit 2; }
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq required" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh required" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
[ "${1:-}" = "--config" ] && { CONFIG="${2:?}"; shift 2; }
[ -f "$CONFIG" ] || { echo "config $CONFIG missing — copy .claude/skills/pickup-task/config.example.json" >&2; exit 2; }

REPO=$(jq -r '.repo // empty' "$CONFIG")
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
[ -n "$REPO" ] || { echo "GitHub repository unknown" >&2; exit 2; }
L_STATUS=$(jq -r '.labels.status // "status:"' "$CONFIG")
L_EPIC=$(jq -r '.labels.epic // "epic:"' "$CONFIG")
L_EPIC_RE=$(jq -r '.labels.epicPattern // ""' "$CONFIG")
DEP_MODE=$(jq -r '.dependencies // "relations"' "$CONFIG")
L_SIZE=$(jq -r '.labels.size // "size:"' "$CONFIG")
L_PRIO=$(jq -r '.labels.priority // "priority:"' "$CONFIG")
L_WAIT=$(jq -r '.labels.awaitingHuman // "awaiting-human"' "$CONFIG")
L_EXCL=$(jq -c '.labels.exclude // []' "$CONFIG")
L_MARK=$(jq -r '.labels.marker // "backlog"' "$CONFIG")
TTL=$(jq -r '.cache.ttlSeconds // 45' "$CONFIG")
HERE="$(cd "$(dirname "$0")" && pwd)"
# Cache in the COMMON git dir (not the worktree's): a write made from any
# checkout invalidates the read of all the others.
GITCOMMON="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$GITCOMMON" ] || GITCOMMON="$(cd "$(git rev-parse --git-common-dir)" && pwd)"
CACHE="$GITCOMMON/pickup-board.json"
STATUSES="ready inProgress inReview blocked done"

valid_status() { case " $STATUSES " in *" $1 "*) return 0 ;; *) echo "unknown status '$1' (expected: $STATUSES)" >&2; return 1 ;; esac; }
invalidate() { rm -f "$CACHE"; }

# --- the projection onto the GitHub Project -----------------------------------
# The board is authoritative, the card follows. The attribute is read from the
# cache already at hand (no extra network read), and failure is swallowed: a
# misplaced card is repaired by `project.sh sync`, it never fails anything here.
cached_field() { # cached_field <number> <field>
  [ -f "$CACHE" ] || return 0
  jq -r --argjson n "$1" --arg f "$2" '[.[] | select(.number == $n)] | .[0][$f] // empty' "$CACHE" 2>/dev/null
}
project_place() { # project_place <number> <status> [--awaiting|--free]
  local n="$1" s="${2:-}" mode="${3:-auto}" flag=""
  [ -n "$s" ] && [ -x "$HERE/project.sh" ] || return 0
  case "$mode" in
    --awaiting) flag="--awaiting" ;;
    --free)     flag="" ;;
    *)          [ "$(cached_field "$n" awaitingHuman)" = "true" ] && flag="--awaiting" ;;
  esac
  "$HERE/project.sh" --config "$CONFIG" place "$n" "$s" $flag >/dev/null 2>&1 || true
}

# --- the board, in a single read ----------------------------------------------
# One `gh issue list` carries everything: status, assignee, dependencies, epic,
# size, priority, awaiting-human. Short cache, invalidated by every write.
TASK_ID='
  def task_id:
    first(
      (capture("^\\[(?<id>[A-Za-z]+[0-9]*-[0-9]+)\\]\\s+(?<title>.+)$")),
      (capture("^(?<id>[A-Za-z]+[0-9]*-[0-9]+) · (?<title>.+)$")),
      null);'
NORMALIZE="$TASK_ID"'
  map(. + {parsed: (.title | task_id)})
  | map(select(.parsed != null))
  | map(select([.labels[].name] as $ln | ($excl | map(. as $x | select($ln | index($x))) | length) == 0))
  | (map({key: (.number | tostring), value: .parsed.id}) | from_entries) as $idof
  | map(
      ([.labels[].name]) as $lab |
      ((.body // "") | [scan("deps=([A-Za-z0-9,\\-]*)")] | flatten | .[0] // "") as $deps |
      {
        id: .parsed.id,
        title: .parsed.title,
        number: .number,
        url: .url,
        order: .number,
        state: .state,
        status: (
          if (.state | ascii_downcase) == "closed" then "done"
          else ([$lab[] | select(startswith($ls)) | ltrimstr($ls)] | .[0] // "ready")
          end),
        epic: (
          ([$lab[] | select(startswith($le)) | ltrimstr($le)] | .[0])
          // (if $lre == "" then null else ([$lab[] | select(test($lre))] | .[0]) end)
          // null),
        size: ([$lab[] | select(startswith($lz)) | ltrimstr($lz)] | .[0] // null),
        priority: ([$lab[] | select(startswith($lp)) | ltrimstr($lp) | tonumber?] | .[0] // null),
        awaitingHuman: ($lab | index($lw) != null),
        assignee: ([.assignees[].login] | .[0] // null),
        labels: $lab,
        dependsOn: (
          (($deps | split(",") | map(select(length > 0)))
           + [(.blockedBy // [])[] | ($idof[tostring] // "#\(.)")])
          | unique)
      })
  | sort_by([(.priority // 5), .order])'

# Every issue of the repo, open and closed, in the shape NORMALIZE expects.
# GraphQL rather than `gh issue list`: the `blockedBy` relationships are only
# exposed there.
ISSUES_Q='query($owner:String!,$name:String!,$after:String){
  repository(owner:$owner,name:$name){ issues(first:100, after:$after, orderBy:{field:CREATED_AT,direction:ASC}){
    pageInfo{ hasNextPage endCursor }
    nodes{ number title state url body
      labels(first:50){ nodes{ name } }
      assignees(first:10){ nodes{ login } }
      blockedBy(first:50){ nodes{ number } } } } } }'
fetch_issues() { # -> JSON array [{number,title,state,url,body,labels,assignees,blockedBy}]
  local after="" page all="[]" args
  while :; do
    args=(-f owner="${REPO%%/*}" -f name="${REPO##*/}" -f query="$ISSUES_Q")
    [ -n "$after" ] && args+=(-f after="$after")
    page=$(gh api graphql "${args[@]}" 2>/dev/null) || return 1
    all=$(jq -n --argjson all "$all" --argjson page "$page" '$all + [
      $page.data.repository.issues.nodes[]
      | {number, title, state, url, body,
         labels: .labels.nodes, assignees: .assignees.nodes,
         blockedBy: [.blockedBy.nodes[].number]}]') || return 1
    [ "$(printf '%s' "$page" | jq -r '.data.repository.issues.pageInfo.hasNextPage')" = "true" ] || break
    after=$(printf '%s' "$page" | jq -r '.data.repository.issues.pageInfo.endCursor')
  done
  printf '%s\n' "$all"
}

board() { # board [--fresh]
  if [ "${1:-}" != "--fresh" ] && [ -f "$CACHE" ]; then
    AGE=$(( $(date +%s) - $(stat -f %m "$CACHE" 2>/dev/null || stat -c %Y "$CACHE" 2>/dev/null || echo 0) ))
    [ "$AGE" -lt "$TTL" ] && { cat "$CACHE"; return 0; }
  fi
  RAW=$(fetch_issues) || {
    echo "reading the issues failed (network? auth?)" >&2; return 1; }
  printf '%s\n' "$RAW" | jq --arg ls "$L_STATUS" --arg le "$L_EPIC" --arg lre "$L_EPIC_RE" --arg lz "$L_SIZE" \
      --arg lp "$L_PRIO" --arg lw "$L_WAIT" --argjson excl "$L_EXCL" "$NORMALIZE" > "$CACHE" || return 1
  cat "$CACHE"
}

num_of() { # num_of <id> -> issue number, empty if unknown
  board | jq -r --arg i "$1" '[.[] | select(.id == $i)] | .[0].number // empty'
}
require_num() {
  local n; n=$(num_of "$1")
  [ -n "$n" ] || { echo "task unknown on the board: $1 — does its issue exist, titled \"[$1] …\" and without an excluded label? ($0 doctor)" >&2; exit 2; }
  printf '%s' "$n"
}

# --- the queue: the §4 computation, on the in-memory board --------------------
QUEUE_JQ='
  (INDEX(.id)) as $by
  | [ .[]
      | select(.status == "ready" or .status == "blocked")
      | . as $t
      | [ $t.dependsOn[]? | {id: ., status: ($by[.].status // "unknown")} ] as $up
      | ($up | map(select(.status == "inReview")) | map(.id)) as $inreview
      | ($up | map(select(.status != "done" and .status != "inReview"))) as $pending
      | {
          id: $t.id, title: $t.title, epic: $t.epic, size: $t.size, number: $t.number,
          status: $t.status, priority: $t.priority, order: $t.order, url: $t.url,
          upstream: $up,
          verdict: (
            if $t.awaitingHuman then "awaiting-human"
            elif ($pending | length) > 0 then "blocked"
            elif ($inreview | length) > 1 then "blocked"
            elif ($inreview | length) == 1 then "pickable-stack"
            else "pickable" end),
          stackedOn: (if ($pending | length) == 0 and ($inreview | length) == 1 then $inreview[0] else null end),
          reason: (
            if $t.awaitingHuman then "framing awaiting a human answer"
            elif ($pending | length) > 0 then "unmet upstreams: " + ($pending | map(.id + "(" + .status + ")") | join(", "))
            elif ($inreview | length) > 1 then "≥2 upstreams in review (" + ($inreview | join(", ")) + ") — a graph, not a stack"
            elif ($inreview | length) == 1 then "upstream " + $inreview[0] + " in review — branch on top of it"
            else "upstreams satisfied" end)
        } ]
  | sort_by([(.priority // 5), .order])'

# --- writes -------------------------------------------------------------------
set_status() { # set_status <number> <status>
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

post_comment() { # post_comment <number> <kind> <text>
  local n="$1" kind="$2" text="$3"
  printf '<!-- kind: %s -->\n%s\n' "$kind" "$text" \
    | gh issue comment "$n" --repo "$REPO" --body-file - >/dev/null 2>&1 || return 1
  case "$kind" in
    framing-pending)
      gh issue edit "$n" --repo "$REPO" --add-label "$L_WAIT" >/dev/null 2>&1
      project_place "$n" "$(cached_field "$n" status)" --awaiting ;;
    human|framing)
      gh issue edit "$n" --repo "$REPO" --remove-label "$L_WAIT" >/dev/null 2>&1
      project_place "$n" "$(cached_field "$n" status)" --free ;;
  esac
  invalidate
}

cmd="${1:-}"; [ $# -gt 0 ] && shift
case "$cmd" in

  bootstrap)
    DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1
    # The labels that carry state. The content is already in the issues:
    # nothing to project, nothing to sync.
    # '|' separator: the status prefix already contains ':'
    for l in "${L_STATUS}ready|0E8A16|pickable" \
             "${L_STATUS}inProgress|FBCA04|claimed, in progress" \
             "${L_STATUS}inReview|1D76DB|PR open, awaiting merge" \
             "${L_STATUS}blocked|D93F0B|unmet upstream or framing pending" \
             "$L_WAIT|B60205|awaiting a human answer (blocks the queue)"; do
      NAME="${l%%|*}"; REST="${l#*|}"; COLOR="${REST%%|*}"; DESC="${REST#*|}"
      if [ "$DRY" -eq 1 ]; then echo "would create: $NAME ($COLOR) — $DESC"; continue; fi
      gh label create "$NAME" --repo "$REPO" --color "$COLOR" --description "$DESC" --force >/dev/null 2>&1 \
        && echo "label ok: $NAME" || echo "⚠ label $NAME: failed" >&2
    done
    [ "$DRY" -eq 0 ] && invalidate
    echo "bootstrap done — task content already lives in the issues."
    echo "Kanban view: see 'project.sh bootstrap' (reference/setup.md §3a)." ;;

  dep)
    ID="${1:?id required}"; shift
    OP=""; VAL=""
    case "${1:-}" in
      --set|--add) OP="$1"; VAL="${2:?list required, e.g. E7-1,E7-3}" ;;
      "") ;;
      *) echo "usage: dep <id> [--set <a,b> | --add <x>]" >&2; exit 2 ;;
    esac
    N=$(require_num "$ID") || exit 2
    CUR=$(board | jq -r --arg i "$ID" '.[] | select(.id == $i) | .dependsOn | join(",")')
    [ -n "$CUR" ] || CUR_TXT="none"; CUR_TXT="${CUR_TXT:-$CUR}"
    [ -z "$OP" ] && { echo "$CUR_TXT"; exit 0; }
    # Where dependencies are GitHub relationships, this script only reads them:
    # a body marker written here would be a second, competing source.
    [ "$DEP_MODE" = "marker" ] || { echo "dependencies are GitHub 'blockedBy' relationships on this repo (.dependencies in $CONFIG): edit them on issue #$N, not here" >&2; exit 2; }
    if [ "$OP" = "--add" ]; then
      NEW=$(printf '%s,%s' "$CUR" "$VAL" | tr ',' '\n' | awk 'NF && !seen[$0]++' | paste -sd, -)
    else
      NEW="$VAL"
    fi
    # The marker is rewritten in the body; the rest of the body is never touched.
    BODY=$(gh issue view "$N" --repo "$REPO" --json body -q .body) || { echo "reading the body failed" >&2; exit 1; }
    STRIPPED=$(printf '%s\n' "$BODY" | grep -v "<!-- ${L_MARK:-backlog}:" | sed -e :a -e '/^\n*$/{$d;N;ba' -e '}')
    printf '%s\n\n<!-- %s: deps=%s -->\n' "$STRIPPED" "${L_MARK:-backlog}" "$NEW" \
      | gh issue edit "$N" --repo "$REPO" --body-file - >/dev/null || { echo "write failed" >&2; exit 1; }
    invalidate
    NEW_TXT="$NEW"; [ -n "$NEW_TXT" ] || NEW_TXT="none"
    echo "$ID (#$N) : deps $CUR_TXT → $NEW_TXT" ;;

  project) exec "$HERE/project.sh" --config "$CONFIG" "$@" ;;

  refresh) board --fresh >/dev/null && echo "board re-read ($(board | jq 'length') tasks)" ;;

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
      printf '%s\n' "$SEL" | jq -r '"— \(length) task(s)"'
    fi ;;

  show)
    ID="${1:?id required}"; shift
    N=$(require_num "$ID") || exit 2
    if [ "${1:-}" = "--json" ]; then board | jq --arg i "$ID" '.[] | select(.id == $i)'; exit 0; fi
    board | jq -r --arg i "$ID" '.[] | select(.id == $i) |
      "\(.id) — \(.title)\n  issue    : #\(.number)  \(.url)\n  epic     : \(.epic // "-")   priority: \(.priority // "—")\n  status   : \(.status)\n  assignee : \(.assignee // "—")\n  upstream : \(if (.dependsOn | length) == 0 then "none" else (.dependsOn | join(", ")) end)"'
    echo "  --- description (issue #$N) ---"
    gh issue view "$N" --repo "$REPO" --json body -q .body | sed 's/^/  /'
    echo "  --- thread ---"
    gh issue view "$N" --repo "$REPO" --json comments -q '
      if (.comments | length) == 0 then "  (empty)"
      else (.comments[] |
        "  [\(.createdAt)] \((.body | capture("<!-- kind: (?<k>[a-z-]+) -->").k) // "note") (\(.author.login)) — " +
        ((.body | sub("<!-- kind: [a-z-]+ -->\n?"; "")) | split("\n")[0:6] | join("\n    ")))
      end' 2>/dev/null || echo "  (thread unreadable)" ;;

  deps)
    ID="${1:?id required}"
    require_num "$ID" >/dev/null || exit 2
    board | jq -r --arg i "$ID" '
      (INDEX(.id)) as $by |
      "upstream (blocks \($i)):", ([$by[$i].dependsOn[]? | "  \(.) — \($by[.].status // "unknown") (#\($by[.].number // "?"))"] | if length == 0 then ["  none"] else . end | .[]),
      "downstream (blocked by \($i)):", ([.[] | select(.dependsOn | index($i)) | "  \(.id) — \(.status) (#\(.number))"] | if length == 0 then ["  none"] else . end | .[])' ;;

  queue)
    JSON=0; ALL=0
    while [ $# -gt 0 ]; do case "$1" in
      --json) JSON=1; shift ;; --all) ALL=1; shift ;;
      *) echo "usage: queue [--all] [--json]" >&2; exit 2 ;;
    esac; done
    Q=$(board | jq "$QUEUE_JQ") || exit 1
    [ "$ALL" -eq 0 ] && Q=$(printf '%s\n' "$Q" | jq '[.[] | select(.verdict != "blocked")] + [.[] | select(.verdict == "blocked")]')
    if [ "$JSON" -eq 1 ]; then printf '%s\n' "$Q"; else
      printf '%s\n' "$Q" | jq -r '.[] | "\(.verdict)\t#\(.number)\t\(.id)\t[\(.epic // "-")]\t\(.title)\t\(.reason)"' | column -t -s $'\t'
      printf '%s\n' "$Q" | jq -r '"— \([.[] | select(.verdict == "pickable" or .verdict == "pickable-stack")] | length) pickable, \([.[] | select(.verdict == "awaiting-human")] | length) awaiting a human, \([.[] | select(.verdict == "blocked")] | length) blocked"'
    fi ;;

  claim)
    ID="${1:?id required}"; shift
    RESUME=0; [ "${1:-}" = "--resume" ] && RESUME=1
    N=$(require_num "$ID") || exit 2
    ME=$(gh api user -q .login 2>/dev/null) || { echo "gh api user failed" >&2; exit 1; }
    CUR=$(board --fresh | jq -r --arg i "$ID" '.[] | select(.id == $i) | .status')
    OWNER=$(board | jq -r --arg i "$ID" '.[] | select(.id == $i) | .assignee // ""')
    case "$CUR" in
      ready|blocked) ;;
      inProgress)
        { [ "$RESUME" -eq 1 ] && [ "$OWNER" = "$ME" ]; } || { echo "already in progress (assignee: ${OWNER:-—}) — --resume if this really is a resume" >&2; exit 1; } ;;
      *) echo "claim refused: $ID is '$CUR', not ready/blocked" >&2; exit 1 ;;
    esac
    gh issue edit "$N" --repo "$REPO" --add-assignee "$ME" >/dev/null 2>&1 || { echo "assignment failed" >&2; exit 1; }
    set_status "$N" inProgress || { echo "move to inProgress failed" >&2; exit 1; }
    post_comment "$N" pickup "claim from \`$CUR\` by @$ME"
    # re-read: the claim is the lock, check that it took
    board --fresh | jq -r --arg i "$ID" --arg me "$ME" '.[] | select(.id == $i) |
      if .status == "inProgress" and .assignee == $me
      then "claimed: \(.id) — \(.title) [#\(.number), \(.status), \(.assignee)]"
      else "⚠ claim not confirmed: \(.id) is \(.status), assignee \(.assignee // "—") — another session?" end' ;;

  status)
    ID="${1:?id required}"; NEW="${2:?status required}"; shift 2
    MSG=""; [ "${1:-}" = "-m" ] && { MSG="${2:-}"; shift 2; }
    N=$(require_num "$ID") || exit 2
    valid_status "$NEW" || exit 2
    CUR=$(board --fresh | jq -r --arg i "$ID" '.[] | select(.id == $i) | .status')
    [ "$CUR" = "$NEW" ] && { echo "$ID already '$NEW' — nothing to write"; exit 0; }
    set_status "$N" "$NEW" || { echo "transition failed" >&2; exit 1; }
    [ "$NEW" = "ready" ] && { ME=$(gh api user -q .login 2>/dev/null); [ -n "$ME" ] && gh issue edit "$N" --repo "$REPO" --remove-assignee "$ME" >/dev/null 2>&1; invalidate; }
    post_comment "$N" status "\`$CUR\` → \`$NEW\`${MSG:+ — $MSG}"
    echo "$ID (#$N) : $CUR → $NEW" ;;

  branch)
    ID="${1:?id required}"; B="${2:?branch required}"
    N=$(require_num "$ID") || exit 2
    post_comment "$N" branch "branch \`$B\`" && echo "$ID (#$N): branch $B" ;;

  pr)
    ID="${1:?id required}"; U="${2:?url required}"
    N=$(require_num "$ID") || exit 2
    post_comment "$N" pr "PR $U" && echo "$ID (#$N): PR $U" ;;

  comment)
    ID="${1:?id required}"; shift
    KIND="note"; TEXT=""
    while [ $# -gt 0 ]; do case "$1" in
      -m) TEXT="${2:?}"; shift 2 ;;
      -)  TEXT="$(cat)"; shift ;;
      --kind) KIND="${2:?}"; shift 2 ;;
      --human) KIND="human"; shift ;;
      *) echo "usage: comment <id> (-m <text> | -) [--kind <k>|--human]" >&2; exit 2 ;;
    esac; done
    N=$(require_num "$ID") || exit 2
    [ -n "$TEXT" ] || { echo "empty text" >&2; exit 2; }
    post_comment "$N" "$KIND" "$TEXT" && echo "$ID (#$N): entry '$KIND' added" ;;

  log)
    ID="${1:?id required}"
    N=$(require_num "$ID") || exit 2
    gh issue view "$N" --repo "$REPO" --json comments -q '
      if (.comments | length) == 0 then "(empty thread)"
      else (.comments[] |
        "[\(.createdAt)] \((.body | capture("<!-- kind: (?<k>[a-z-]+) -->").k) // "note") (\(.author.login))\n" +
        (.body | sub("<!-- kind: [a-z-]+ -->\n?"; "")) + "\n")
      end' ;;

  num) ID="${1:?id required}"; require_num "$ID" && echo ;;

  doctor)
    FAIL=0
    B=$(board --fresh) || exit 1
    NB=$(printf '%s\n' "$B" | jq 'length')
    DUP=$(printf '%s\n' "$B" | jq -r '[.[].id] | group_by(.) | map(select(length > 1) | .[0]) | join(", ")')
    [ -n "$DUP" ] && { echo "✗ duplicate ids (two issues for one task): $DUP"; FAIL=1; }
    UNKNOWN=$(printf '%s\n' "$B" | jq -r '(map(.id)) as $ids | .[] | . as $t | .dependsOn[] | select(. as $d | ($ids | index($d)) == null) | "\($t.id) → \(.)"')
    [ -n "$UNKNOWN" ] && { echo "✗ dependencies on tasks unknown to the board:"; echo "$UNKNOWN" | sed 's/^/    /'; FAIL=1; }
    CYCLE=$(printf '%s\n' "$B" | jq -r '(INDEX(.id)) as $by | [.[] | . as $t | select([$by[$t.dependsOn[]?].dependsOn[]?] | index($t.id)) | .id] | join(", ")')
    [ -n "$CYCLE" ] && { echo "✗ dependency cycle (direct round trip): $CYCLE"; FAIL=1; }
    NOSTATUS=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select(.state != "CLOSED") | select([.labels[] | select(startswith($ls))] | length == 0) | .id] | join(", ")')
    [ -n "$NOSTATUS" ] && { echo "⚠ open without a status label (read as 'ready'): $NOSTATUS"; }
    MANYST=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select([.labels[] | select(startswith($ls))] | length > 1) | .id] | join(", ")')
    [ -n "$MANYST" ] && { echo "✗ several status labels: $MANYST"; FAIL=1; }
    CLOSEDST=$(printf '%s\n' "$B" | jq -r --arg ls "$L_STATUS" '[.[] | select(.state == "CLOSED") | select([.labels[] | select(startswith($ls))] | length > 0) | .id] | join(", ")')
    [ -n "$CLOSEDST" ] && echo "⚠ closed but still carrying a status label: $CLOSEDST"
    MANY=$(printf '%s\n' "$B" | jq -r '[.[] | select(.status == "inProgress")] | map(.id) | join(", ")')
    case "$MANY" in *,*) echo "⚠ several 'inProgress' tasks ($MANY) — normal if several agents work in parallel (one worktree each, see worktree.sh list); suspicious otherwise";; esac
    # Open issues the board does not see: either on purpose (epic, doc), or the
    # title lacks the "[<ID>] " prefix and the task is invisible.
    ORPHAN=$(gh issue list --repo "$REPO" --state open --limit 1000 --json number,title,labels 2>/dev/null \
      | jq -r --argjson excl "$L_EXCL" "$TASK_ID"' [.[]
          | select((.title | task_id) == null)
          | select([.labels[].name] as $ln | ($excl | map(. as $x | select($ln | index($x))) | length) == 0)
          | "#\(.number) \(.title)"] | .[]')
    [ -n "$ORPHAN" ] && { echo "⚠ open issues outside the board (title without \"[<ID>] \", neither epic nor doc):"; echo "$ORPHAN" | sed 's/^/    /'; }
    # The projection never blocks: its drift is reported, repaired by
    # `project.sh sync`, and never makes the board inconsistent.
    if [ -x "$HERE/project.sh" ]; then
      PDRIFT=$("$HERE/project.sh" --config "$CONFIG" sync --json 2>/dev/null | jq 'length' 2>/dev/null)
      case "${PDRIFT:-}" in
        ''|0) ;;
        *) echo "⚠ $PDRIFT GitHub Project card(s) drifting — 'board.sh project sync'" ;;
      esac
    fi
    [ "$FAIL" -eq 0 ] && echo "doctor OK — $NB tasks on the board"
    exit "$FAIL" ;;

  ""|-h|--help|help)
    sed -n '2,34p' "$0" | sed 's/^# \{0,1\}//' ;;

  *) echo "unknown command: $cmd (see: $0 --help)" >&2; exit 2 ;;
esac
