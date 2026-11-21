#!/usr/bin/env bash
# The board's projection onto the GitHub Project (v2) — columns, priority, epic.
#
#   project.sh bootstrap [--dry-run]      creates/completes the columns and fields
#   project.sh place <number> <status> [--awaiting]
#                                         moves ONE card (called by board.sh)
#   project.sh column <number> <column>   puts ONE card in a named column
#                                         (called by qa-board.sh, outside the board)
#   project.sh sync [--dry-run] [--json]  realigns the whole project on the board
#   project.sh doctor                     access, fields, columns, drift
#   project.sh fields                     the resolved ids, for debugging
#
# The project is a PROJECTION, never a source of truth: the issues' labels
# are authoritative (see reference/board.md), the column follows. Nothing reads
# the project to decide — `queue` stays a computation over the issues. Same
# principle as a derived status: a node's status is derived, never
# stored.
#
# Two guard rails carry the rest:
#   1. a `terminal` column (`.project.terminal`) belongs to the human:
#      never written to, and a card is never moved out of it;
#   2. a projection failure never breaks a board write —
#      `place` is called best-effort, `sync` repairs the drift afterwards.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "not a git repository: $ROOT" >&2; exit 2; }
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq required" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh required" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
[ "${1:-}" = "--config" ] && { CONFIG="${2:?}"; shift 2; }
[ -f "$CONFIG" ] || { echo "config $CONFIG missing" >&2; exit 2; }

HERE="$(cd "$(dirname "$0")" && pwd)"
ENABLED=$(jq -r '.project.enabled // false' "$CONFIG")
P_OWNER=$(jq -r '.project.owner // empty' "$CONFIG")
P_NUM=$(jq -r '.project.number // empty' "$CONFIG")
F_STATUS=$(jq -r '.project.fields.status // "Status"' "$CONFIG")
F_PRIO=$(jq -r '.project.fields.priority // empty' "$CONFIG")
F_EPIC=$(jq -r '.project.fields.epic // empty' "$CONFIG")
COLUMNS=$(jq -c '.project.columns // {}' "$CONFIG")
ORDER=$(jq -c '.project.order // []' "$CONFIG")
TERMINAL=$(jq -c '.project.terminal // []' "$CONFIG")
REPO=$(jq -r '.repo // empty' "$CONFIG")
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
R_OWNER="${REPO%%/*}"; R_NAME="${REPO##*/}"

GITCOMMON="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"
[ -n "$GITCOMMON" ] || GITCOMMON="$(cd "$(git rev-parse --git-common-dir)" && pwd)"
META="$GITCOMMON/pickup-project.json"
META_TTL=900

off() { # a disabled projection is not an error: the board lives without it
  [ "$ENABLED" = "true" ] && return 1
  return 0
}

# --- project metadata: id, fields, options. Long-lived ------------------------
# Option ids only change at `bootstrap`, which invalidates this cache.
META_FRAG='fragment P on ProjectV2 {
  id title url
  fields(first:50){ nodes{
    __typename
    ... on ProjectV2Field { id name dataType }
    ... on ProjectV2SingleSelectField { id name options{ id name color description } }
  } }
}'
# A project belongs to a user OR an organization, and querying both roots
# at once makes `gh` exit with an error on the one that doesn't exist: try
# one, then the other.
meta_try() { # meta_try <user|organization> -> the project, or nothing
  gh api graphql -f owner="$P_OWNER" -F number="$P_NUM" \
    -f query="query(\$owner:String!,\$number:Int!){ $1(login:\$owner){
      projectV2(number:\$number){ ...P } } } $META_FRAG" 2>/dev/null \
    | jq -e ".data.$1.projectV2 | select(. != null)" 2>/dev/null
}

meta() { # meta [--fresh] -> { id, url, fields: [...] }
  if [ "${1:-}" != "--fresh" ] && [ -f "$META" ]; then
    AGE=$(( $(date +%s) - $(stat -f %m "$META" 2>/dev/null || stat -c %Y "$META" 2>/dev/null || echo 0) ))
    [ "$AGE" -lt "$META_TTL" ] && { cat "$META"; return 0; }
  fi
  [ -n "$P_OWNER" ] && [ -n "$P_NUM" ] || { echo "config .project.owner/.number missing" >&2; return 1; }
  local out; out=$(meta_try user) || out=$(meta_try organization)
  if [ -z "$out" ]; then
    gh auth status 2>&1 | grep -qi 'project' \
      || echo "token without project scope? — 'gh auth refresh -s project'" >&2
    echo "project $P_OWNER/$P_NUM unreadable (neither user nor organization)" >&2
    return 1
  fi
  printf '%s\n' "$out" > "$META"
  cat "$META"
}
invalidate_meta() { rm -f "$META"; }

project_id() { meta | jq -r '.id'; }
field_id()   { meta | jq -r --arg n "$1" '.fields.nodes[] | select(.name == $n) | .id' | head -1; }
option_id()  { meta | jq -r --arg n "$1" --arg o "$2" \
                 '.fields.nodes[] | select(.name == $n) | .options[]? | select(.name == $o) | .id' | head -1; }
# The epic option carries the board's epic either as its whole name ("E7") or
# as a prefix followed by a title ("E7 – Base interface").
EPIC_MATCH='def epic_match($e): . == $e or startswith($e + " ");'
epic_option_id() { meta | jq -r --arg n "$1" --arg e "$2" "$EPIC_MATCH"'
                 .fields.nodes[] | select(.name == $n) | .options[]? | select(.name | epic_match($e)) | .id' | head -1; }

# --- the mapping table: board status -> column --------------------------------
column_of() { # column_of <status> <awaiting: true|false>
  local s="$1" awaiting="${2:-false}" key
  key="$s"
  [ "$awaiting" = "true" ] && key="awaitingHuman"
  printf '%s' "$COLUMNS" | jq -r --arg k "$key" --arg s "$s" '.[$k] // .[$s] // empty'
}
is_terminal() { printf '%s' "$TERMINAL" | jq -e --arg c "$1" 'index($c) != null' >/dev/null 2>&1; }

# --- GraphQL writes -----------------------------------------------------------
gql() { # gql <query> <JSON variables> — `gh -F` cannot carry a list
  jq -n --arg q "$1" --argjson v "$2" '{query: $q, variables: $v}' \
    | gh api graphql --input - 2>&1
}
set_select() { # set_select <itemId> <fieldId> <optionId>
  gh api graphql -f query='mutation($p:ID!,$i:ID!,$f:ID!,$o:String!){
    updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$f,
      value:{singleSelectOptionId:$o}}){ projectV2Item{ id } } }' \
    -f p="$(project_id)" -f i="$1" -f f="$2" -f o="$3" >/dev/null 2>&1
}
set_number() { # set_number <itemId> <fieldId> <n>
  gh api graphql -f query='mutation($p:ID!,$i:ID!,$f:ID!,$n:Float!){
    updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$f,
      value:{number:$n}}){ projectV2Item{ id } } }' \
    -f p="$(project_id)" -f i="$1" -f f="$2" -F n="$3" >/dev/null 2>&1
}

ITEM_Q='query($owner:String!,$name:String!,$number:Int!,$sf:String!){
  repository(owner:$owner,name:$name){ issue(number:$number){ id
    projectItems(first:20){ nodes{ id project{ id }
      status: fieldValueByName(name:$sf){
        ... on ProjectV2ItemFieldSingleSelectValue { name } } } } } } }'

item_of() { # item_of <number> -> "<itemId>\t<current column>", adds the card if missing
  local n="$1" pid; pid=$(project_id) || return 1
  local raw; raw=$(gh api graphql -f query="$ITEM_Q" -f owner="$R_OWNER" -f name="$R_NAME" \
                     -F number="$n" -f sf="$F_STATUS" 2>/dev/null) || return 1
  local issue; issue=$(printf '%s' "$raw" | jq -r '.data.repository.issue.id // empty')
  [ -n "$issue" ] || { echo "issue #$n not found" >&2; return 1; }
  local found; found=$(printf '%s' "$raw" | jq -r --arg p "$pid" \
    '[.data.repository.issue.projectItems.nodes[] | select(.project.id == $p)] | .[0]
     | if . == null then empty else "\(.id)\t\(.status.name // "")" end')
  [ -n "$found" ] && { printf '%s' "$found"; return 0; }
  # Missing from the project: an issue created afterwards joins the board here.
  local added; added=$(gh api graphql -f query='mutation($p:ID!,$c:ID!){
      addProjectV2ItemById(input:{projectId:$p,contentId:$c}){ item{ id } } }' \
    -f p="$pid" -f c="$issue" 2>/dev/null | jq -r '.data.addProjectV2ItemById.item.id // empty')
  [ -n "$added" ] || { echo "adding #$n to the project failed" >&2; return 1; }
  printf '%s\t' "$added"
}

place_one() { # place_one <number> <column> [priority] [epic]
              # 0 = written · 4 = already up to date · 3 = terminal column · 1 = failure
  local n="$1" col="$2" prio="${3:-}" epic="${4:-}"
  local sfid oid pair itemid cur
  sfid=$(field_id "$F_STATUS"); [ -n "$sfid" ] || { echo "field '$F_STATUS' missing from the project" >&2; return 1; }
  oid=$(option_id "$F_STATUS" "$col"); [ -n "$oid" ] || { echo "column '$col' missing — 'project.sh bootstrap'" >&2; return 1; }
  pair=$(item_of "$n") || return 1
  itemid="${pair%%$'\t'*}"; cur="${pair#*$'\t'}"
  # The human's lane: a card is never moved out of it.
  is_terminal "$cur" && { echo "#$n left in '$cur' (terminal column)"; return 3; }
  local wrote=4
  if [ "$cur" != "$col" ]; then
    set_select "$itemid" "$sfid" "$oid" || { echo "writing the column of #$n failed" >&2; return 1; }
    wrote=0
  fi
  if [ -n "$F_PRIO" ] && [ -n "$prio" ]; then
    local pfid; pfid=$(field_id "$F_PRIO")
    [ -n "$pfid" ] && { set_number "$itemid" "$pfid" "$prio" && wrote=0; }
  fi
  if [ -n "$F_EPIC" ] && [ -n "$epic" ]; then
    local efid eoid; efid=$(field_id "$F_EPIC"); eoid=$(epic_option_id "$F_EPIC" "$epic")
    [ -n "$efid" ] && [ -n "$eoid" ] && { set_select "$itemid" "$efid" "$eoid" && wrote=0; }
  fi
  return "$wrote"
}

# --- the project's state, in one paginated read -------------------------------
ITEMS_Q='query($p:ID!,$after:String,$sf:String!,$pf:String!,$ef:String!){
  node(id:$p){ ... on ProjectV2 { items(first:100, after:$after){
    pageInfo{ hasNextPage endCursor }
    nodes{ id
      content{ ... on Issue { number } ... on PullRequest { number } }
      status: fieldValueByName(name:$sf){
        ... on ProjectV2ItemFieldSingleSelectValue { name } }
      prio: fieldValueByName(name:$pf){
        ... on ProjectV2ItemFieldNumberValue { number } }
      epic: fieldValueByName(name:$ef){
        ... on ProjectV2ItemFieldSingleSelectValue { name } } } } } } }'

items() { # items -> [ {number, item, column, priority, epic} ]
  local pid after="" out="[]" page
  pid=$(project_id) || return 1
  while :; do
    if [ -z "$after" ]; then
      page=$(gh api graphql -f query="$ITEMS_Q" -f p="$pid" -f sf="$F_STATUS" \
               -f pf="${F_PRIO:-Priority}" -f ef="${F_EPIC:-Epic}" 2>/dev/null) || return 1
    else
      page=$(gh api graphql -f query="$ITEMS_Q" -f p="$pid" -f sf="$F_STATUS" \
               -f pf="${F_PRIO:-Priority}" -f ef="${F_EPIC:-Epic}" -f after="$after" 2>/dev/null) || return 1
    fi
    out=$(jq -n --argjson acc "$out" --argjson p "$page" \
      '$acc + [$p.data.node.items.nodes[] | select(.content.number != null)
               | {number: .content.number, item: .id, column: (.status.name // ""),
                  priority: .prio.number, epic: .epic.name}]')
    [ "$(printf '%s' "$page" | jq -r '.data.node.items.pageInfo.hasNextPage')" = "true" ] || break
    after=$(printf '%s' "$page" | jq -r '.data.node.items.pageInfo.endCursor')
  done
  printf '%s\n' "$out"
}

# --- the board <-> project diff -----------------------------------------------
drift() { # drift -> [ {id, number, want, have, priority, epic} ] limited to the gaps
  local board proj
  board=$("$HERE/board.sh" --config "$CONFIG" list --json) || return 1
  proj=$(items) || return 1
  jq -n --argjson b "$board" --argjson p "$proj" --argjson cols "$COLUMNS" \
        --argjson term "$TERMINAL" "$EPIC_MATCH"'
    def epic_drift($t; $card): $t.epic != null and ((($card.epic // "") | epic_match($t.epic)) | not);
    (INDEX($p[]; .number|tostring)) as $by
    | [ $b[]
        | . as $t
        | (if $t.awaitingHuman then ($cols.awaitingHuman // $cols[$t.status])
           else $cols[$t.status] end) as $want
        | ($by[$t.number|tostring]) as $card
        | ($card.column // null) as $have
        | select($want != null)
        | select($have == null or ($term | index($have)) == null)
        | select($have != $want
                 or ($t.priority != null and $card.priority != $t.priority)
                 or epic_drift($t; $card))
        | {id: $t.id, number: $t.number, want: $want, have: ($have // "—"),
           priority: $t.priority, epic: $t.epic,
           also: ([ (if ($t.priority != null and $card.priority != $t.priority)
                     then "priority \($t.priority)" else empty end),
                    (if epic_drift($t; $card)
                     then "epic \($t.epic)" else empty end) ] | join(", ")) } ]'
}

cmd="${1:-}"; [ $# -gt 0 ] && shift
case "$cmd" in

  bootstrap)
    off && { echo "projection disabled (.project.enabled=false) — nothing to do"; exit 0; }
    DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1
    M=$(meta --fresh) || exit 1
    PID=$(printf '%s' "$M" | jq -r '.id')
    # 1. The columns. COMPLETE the existing list (ids preserved): rewriting
    #    the options from scratch would wipe the column of every card already placed.
    SFID=$(printf '%s' "$M" | jq -r --arg n "$F_STATUS" '.fields.nodes[] | select(.name==$n) | .id')
    [ -n "$SFID" ] || { echo "field '$F_STATUS' missing from the project" >&2; exit 1; }
    WANT=$(printf '%s' "$ORDER" | jq -r '.[]')
    MISSING=$(printf '%s' "$M" | jq -r --arg n "$F_STATUS" --argjson w "$ORDER" \
      '[.fields.nodes[] | select(.name==$n) | .options[].name] as $have
       | [$w[] | select(. as $c | ($have | index($c)) == null)] | join(", ")')
    if [ -n "$MISSING" ]; then
      echo "columns to create: $MISSING"
      if [ "$DRY" -eq 0 ]; then
        COLOR='{"Backlog":"GRAY","Ready":"BLUE","In progress":"YELLOW","In review":"ORANGE","Done":"PURPLE","Todo":"BLUE","In Progress":"YELLOW","In Review":"ORANGE","Merged":"PURPLE","Deployed":"GREEN","Blocked":"RED"}'
        OPTS=$(printf '%s' "$M" | jq -c --arg n "$F_STATUS" --argjson w "$ORDER" --argjson c "$COLOR" \
          '[.fields.nodes[] | select(.name==$n) | .options[]] as $have
           | [ $w[] | . as $name
               | (($have[] | select(.name==$name)) // {name:$name, color:($c[$name]//"GRAY"), description:""})
               | {id: (.id // null), name: .name, color: .color, description: (.description // "")}
               | with_entries(select(.value != null)) ]')
        OUT=$(gql 'mutation($f:ID!,$o:[ProjectV2SingleSelectFieldOptionInput!]){
            updateProjectV2Field(input:{fieldId:$f,singleSelectOptions:$o}){
              projectV2Field{ ... on ProjectV2SingleSelectField { id } } } }' \
          "$(jq -n --arg f "$SFID" --argjson o "$OPTS" '{f: $f, o: $o}')")
        printf '%s' "$OUT" | jq -e '.data.updateProjectV2Field' >/dev/null 2>&1 \
          || { echo "updating the columns failed: $(printf '%s' "$OUT" | head -2)" >&2; exit 1; }
        echo "columns ok: $(printf '%s' "$ORDER" | jq -r 'join(" | ")')"
      fi
    else echo "columns ok: $(printf '%s' "$ORDER" | jq -r 'join(" | ")')"; fi
    # 2. Priority (number) and epic (list), fed from the labels.
    if [ -n "$F_PRIO" ] && [ -z "$(printf '%s' "$M" | jq -r --arg n "$F_PRIO" '.fields.nodes[]|select(.name==$n)|.id')" ]; then
      echo "field '$F_PRIO' to create (number)"
      [ "$DRY" -eq 0 ] && gh api graphql -f query='mutation($p:ID!,$n:String!){
          createProjectV2Field(input:{projectId:$p,dataType:NUMBER,name:$n}){ projectV2Field{ ... on ProjectV2Field { id } } } }' \
        -f p="$PID" -f n="$F_PRIO" >/dev/null && echo "field '$F_PRIO' created"
    fi
    if [ -n "$F_EPIC" ] && [ -z "$(printf '%s' "$M" | jq -r --arg n "$F_EPIC" '.fields.nodes[]|select(.name==$n)|.id')" ]; then
      EPICS=$("$HERE/board.sh" --config "$CONFIG" list --json | jq -c '[.[].epic|select(.!=null)]|unique|map({name:.,color:"BLUE",description:""})')
      echo "field '$F_EPIC' to create (list: $(printf '%s' "$EPICS" | jq -r 'map(.name)|join(", ")'))"
      if [ "$DRY" -eq 0 ]; then
        OUT=$(gql 'mutation($p:ID!,$n:String!,$o:[ProjectV2SingleSelectFieldOptionInput!]){
            createProjectV2Field(input:{projectId:$p,dataType:SINGLE_SELECT,name:$n,singleSelectOptions:$o}){
              projectV2Field{ ... on ProjectV2SingleSelectField { id } } } }' \
          "$(jq -n --arg p "$PID" --arg n "$F_EPIC" --argjson o "$EPICS" '{p: $p, n: $n, o: $o}')")
        printf '%s' "$OUT" | jq -e '.data.createProjectV2Field' >/dev/null 2>&1 \
          && echo "field '$F_EPIC' created" \
          || echo "⚠ field '$F_EPIC' not created: $(printf '%s' "$OUT" | head -2)" >&2
      fi
    fi
    [ "$DRY" -eq 0 ] && invalidate_meta
    echo "project bootstrap done — $(printf '%s' "$M" | jq -r '.url')" ;;

  place)
    off && exit 0
    N="${1:?issue number required}"; S="${2:?status required}"; shift 2
    WAIT=false; [ "${1:-}" = "--awaiting" ] && WAIT=true
    COL=$(column_of "$S" "$WAIT")
    [ -n "$COL" ] || { echo "no column for status '$S'" >&2; exit 1; }
    place_one "$N" "$COL"; RC=$?
    case "$RC" in
      0) echo "#$N → $COL" ;;
      3|4) : ;;
      *) exit "$RC" ;;
    esac ;;

  column)
    off && exit 0
    N="${1:?issue number required}"; COL="${2:?column required}"
    place_one "$N" "$COL"; RC=$?
    case "$RC" in
      0) echo "#$N → $COL" ;;
      3|4) : ;;
      *) exit "$RC" ;;
    esac ;;

  sync)
    off && { echo "projection disabled — nothing to sync"; exit 0; }
    DRY=0; JSON=0
    while [ $# -gt 0 ]; do case "$1" in
      --dry-run) DRY=1; shift ;; --json) JSON=1; shift ;;
      *) echo "usage: sync [--dry-run] [--json]" >&2; exit 2 ;;
    esac; done
    D=$(drift) || exit 1
    [ "$JSON" -eq 1 ] && { printf '%s\n' "$D"; exit 0; }
    NB=$(printf '%s' "$D" | jq 'length')
    [ "$NB" -eq 0 ] && { echo "project up to date — no drift"; exit 0; }
    printf '%s' "$D" | jq -r '.[]
      | "  \(.id) (#\(.number)) : "
      + (if .have == .want then (.also // "") else "\(.have) → \(.want)"
           + (if (.also // "") == "" then "" else "  [\(.also)]" end) end)'
    [ "$DRY" -eq 1 ] && { echo "— $NB card(s) to move (dry-run)"; exit 0; }
    FAIL=0
    while IFS=$'\t' read -r n want prio epic; do
      place_one "$n" "$want" "$prio" "$epic" >/dev/null
      case "$?" in 0|3|4) ;; *) FAIL=$((FAIL+1)) ;; esac
    done < <(printf '%s' "$D" | jq -r '.[] | [.number, .want, (.priority // ""), (.epic // "")] | @tsv')
    [ "$FAIL" -eq 0 ] && echo "— $NB card(s) moved" || { echo "— $NB card(s), $FAIL failure(s)" >&2; exit 1; } ;;

  doctor)
    off && { echo "projection disabled (.project.enabled=false)"; exit 0; }
    FAIL=0
    M=$(meta --fresh) || { echo "✗ project unreachable"; exit 1; }
    echo "✓ project: $(printf '%s' "$M" | jq -r '.title') — $(printf '%s' "$M" | jq -r '.url')"
    for f in "$F_STATUS" "$F_PRIO" "$F_EPIC"; do
      [ -n "$f" ] || continue
      if [ -n "$(printf '%s' "$M" | jq -r --arg n "$f" '.fields.nodes[]|select(.name==$n)|.id')" ]
      then echo "✓ field '$f'"; else echo "✗ field '$f' missing — 'project.sh bootstrap'"; FAIL=1; fi
    done
    MISS=$(printf '%s' "$COLUMNS" | jq -r --argjson m "$(printf '%s' "$M" | jq -c --arg n "$F_STATUS" '[.fields.nodes[]|select(.name==$n)|.options[].name]')" \
      '[.[] | select(. as $c | ($m | index($c)) == null)] | unique | join(", ")')
    [ -n "$MISS" ] && { echo "✗ missing columns: $MISS — 'project.sh bootstrap'"; FAIL=1; } \
                   || echo "✓ every column of the table exists"
    D=$(drift) && echo "$(printf '%s' "$D" | jq 'length') card(s) drifting — 'project.sh sync' repairs" \
                || { echo "✗ drift unreadable"; FAIL=1; }
    exit "$FAIL" ;;

  fields)
    off && { echo "projection disabled"; exit 0; }
    meta | jq -r '.fields.nodes[] | "\(.id)\t\(.name)\t\((.options // []) | map(.name) | join(" | "))"' | column -t -s $'\t' ;;

  ""|-h|--help|help) sed -n '2,25p' "$0" | sed 's/^# \{0,1\}//' ;;
  *) echo "unknown command: $cmd (see: $0 --help)" >&2; exit 2 ;;
esac
