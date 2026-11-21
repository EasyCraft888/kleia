#!/usr/bin/env bash
# La projection du tableau sur le GitHub Project (v2) — colonnes, priorité, epic.
#
#   project.sh bootstrap [--dry-run]      crée/complète les colonnes et les champs
#   project.sh place <numéro> <statut> [--awaiting]
#                                         replace UNE carte (appelé par board.sh)
#   project.sh column <numéro> <colonne>  place UNE carte dans une colonne nommée
#                                         (appelé par qa-board.sh, hors tableau)
#   project.sh sync [--dry-run] [--json]  réaligne tout le projet sur le tableau
#   project.sh doctor                     accès, champs, colonnes, dérive
#   project.sh fields                     les ids résolus, pour déboguer
#
# Le projet est une PROJECTION, jamais une source de vérité : les labels des
# issues font foi (cf. reference/board.md), la colonne suit. Rien ne lit le
# projet pour décider — `queue` reste un calcul sur les issues. C'est le même
# principe que le moteur du produit : le statut d'un nœud se dérive, il ne se
# stocke pas.
#
# Deux garde-fous portent le reste :
#   1. une colonne `terminal` (`.project.terminal`) appartient à l'humain :
#      on n'y écrit jamais, et on n'en sort jamais une carte ;
#   2. un échec de projection ne casse jamais une écriture du tableau —
#      `place` est appelé en best-effort, `sync` répare la dérive ensuite.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "pas un dépôt git: $ROOT" >&2; exit 2; }
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq requis" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh requis" >&2; exit 2; }

CONFIG="${BOARD_CONFIG:-.claude/board.json}"
[ "${1:-}" = "--config" ] && { CONFIG="${2:?}"; shift 2; }
[ -f "$CONFIG" ] || { echo "config $CONFIG absente" >&2; exit 2; }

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

off() { # la projection désactivée n'est pas une erreur : le tableau vit sans
  [ "$ENABLED" = "true" ] && return 1
  return 0
}

# --- métadonnées du projet : id, champs, options. Longue durée de vie --------
# Les ids d'options ne changent qu'au `bootstrap`, qui invalide ce cache.
META_FRAG='fragment P on ProjectV2 {
  id title url
  fields(first:50){ nodes{
    __typename
    ... on ProjectV2Field { id name dataType }
    ... on ProjectV2SingleSelectField { id name options{ id name color description } }
  } }
}'
# Un projet appartient à un compte OU à une organisation, et interroger les deux
# racines d'un coup fait sortir `gh` en erreur sur celle qui n'existe pas : on
# essaie l'une, puis l'autre.
meta_try() { # meta_try <user|organization> -> le projet, ou rien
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
  [ -n "$P_OWNER" ] && [ -n "$P_NUM" ] || { echo "config .project.owner/.number manquante" >&2; return 1; }
  local out; out=$(meta_try user) || out=$(meta_try organization)
  if [ -z "$out" ]; then
    gh auth status 2>&1 | grep -qi 'project' \
      || echo "jeton sans portée projet ? — 'gh auth refresh -s project'" >&2
    echo "projet $P_OWNER/$P_NUM illisible (compte ni organisation)" >&2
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

# --- la table de correspondance : statut du tableau -> colonne ---------------
column_of() { # column_of <statut> <awaiting: true|false>
  local s="$1" awaiting="${2:-false}" key
  key="$s"
  [ "$awaiting" = "true" ] && key="awaitingHuman"
  printf '%s' "$COLUMNS" | jq -r --arg k "$key" --arg s "$s" '.[$k] // .[$s] // empty'
}
is_terminal() { printf '%s' "$TERMINAL" | jq -e --arg c "$1" 'index($c) != null' >/dev/null 2>&1; }

# --- écritures GraphQL -------------------------------------------------------
gql() { # gql <requête> <variables JSON> — `gh -F` ne sait pas porter une liste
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

item_of() { # item_of <numéro> -> "<itemId>\t<colonne actuelle>", ajoute la carte si absente
  local n="$1" pid; pid=$(project_id) || return 1
  local raw; raw=$(gh api graphql -f query="$ITEM_Q" -f owner="$R_OWNER" -f name="$R_NAME" \
                     -F number="$n" -f sf="$F_STATUS" 2>/dev/null) || return 1
  local issue; issue=$(printf '%s' "$raw" | jq -r '.data.repository.issue.id // empty')
  [ -n "$issue" ] || { echo "issue #$n introuvable" >&2; return 1; }
  local found; found=$(printf '%s' "$raw" | jq -r --arg p "$pid" \
    '[.data.repository.issue.projectItems.nodes[] | select(.project.id == $p)] | .[0]
     | if . == null then empty else "\(.id)\t\(.status.name // "")" end')
  [ -n "$found" ] && { printf '%s' "$found"; return 0; }
  # Absente du projet : une issue créée après coup rejoint le tableau ici.
  local added; added=$(gh api graphql -f query='mutation($p:ID!,$c:ID!){
      addProjectV2ItemById(input:{projectId:$p,contentId:$c}){ item{ id } } }' \
    -f p="$pid" -f c="$issue" 2>/dev/null | jq -r '.data.addProjectV2ItemById.item.id // empty')
  [ -n "$added" ] || { echo "ajout de #$n au projet échoué" >&2; return 1; }
  printf '%s\t' "$added"
}

place_one() { # place_one <numéro> <colonne> [priorité] [epic]
              # 0 = écrit · 4 = déjà à jour · 3 = colonne terminale · 1 = échec
  local n="$1" col="$2" prio="${3:-}" epic="${4:-}"
  local sfid oid pair itemid cur
  sfid=$(field_id "$F_STATUS"); [ -n "$sfid" ] || { echo "champ '$F_STATUS' absent du projet" >&2; return 1; }
  oid=$(option_id "$F_STATUS" "$col"); [ -n "$oid" ] || { echo "colonne '$col' absente — 'project.sh bootstrap'" >&2; return 1; }
  pair=$(item_of "$n") || return 1
  itemid="${pair%%$'\t'*}"; cur="${pair#*$'\t'}"
  # La voie de l'humain : on n'en sort jamais une carte.
  is_terminal "$cur" && { echo "#$n laissée en '$cur' (colonne terminale)"; return 3; }
  local wrote=4
  if [ "$cur" != "$col" ]; then
    set_select "$itemid" "$sfid" "$oid" || { echo "écriture de la colonne de #$n échouée" >&2; return 1; }
    wrote=0
  fi
  if [ -n "$F_PRIO" ] && [ -n "$prio" ]; then
    local pfid; pfid=$(field_id "$F_PRIO")
    [ -n "$pfid" ] && { set_number "$itemid" "$pfid" "$prio" && wrote=0; }
  fi
  if [ -n "$F_EPIC" ] && [ -n "$epic" ]; then
    local efid eoid; efid=$(field_id "$F_EPIC"); eoid=$(option_id "$F_EPIC" "$epic")
    [ -n "$efid" ] && [ -n "$eoid" ] && { set_select "$itemid" "$efid" "$eoid" && wrote=0; }
  fi
  return "$wrote"
}

# --- l'état du projet, en une lecture paginée -------------------------------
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

# --- le diff tableau <-> projet ----------------------------------------------
drift() { # drift -> [ {id, number, want, have, priority, epic} ] limité aux écarts
  local board proj
  board=$("$HERE/board.sh" --config "$CONFIG" list --json) || return 1
  proj=$(items) || return 1
  jq -n --argjson b "$board" --argjson p "$proj" --argjson cols "$COLUMNS" \
        --argjson term "$TERMINAL" '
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
                 or ($t.epic != null and $card.epic != $t.epic))
        | {id: $t.id, number: $t.number, want: $want, have: ($have // "—"),
           priority: $t.priority, epic: $t.epic,
           also: ([ (if ($t.priority != null and $card.priority != $t.priority)
                     then "priorité \($t.priority)" else empty end),
                    (if ($t.epic != null and $card.epic != $t.epic)
                     then "epic \($t.epic)" else empty end) ] | join(", ")) } ]'
}

cmd="${1:-}"; [ $# -gt 0 ] && shift
case "$cmd" in

  bootstrap)
    off && { echo "projection désactivée (.project.enabled=false) — rien à faire"; exit 0; }
    DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1
    M=$(meta --fresh) || exit 1
    PID=$(printf '%s' "$M" | jq -r '.id')
    # 1. Les colonnes. On COMPLÈTE la liste existante (ids préservés) : réécrire
    #    les options de zéro effacerait la colonne de chaque carte déjà placée.
    SFID=$(printf '%s' "$M" | jq -r --arg n "$F_STATUS" '.fields.nodes[] | select(.name==$n) | .id')
    [ -n "$SFID" ] || { echo "champ '$F_STATUS' absent du projet" >&2; exit 1; }
    WANT=$(printf '%s' "$ORDER" | jq -r '.[]')
    MISSING=$(printf '%s' "$M" | jq -r --arg n "$F_STATUS" --argjson w "$ORDER" \
      '[.fields.nodes[] | select(.name==$n) | .options[].name] as $have
       | [$w[] | select(. as $c | ($have | index($c)) == null)] | join(", ")')
    if [ -n "$MISSING" ]; then
      echo "colonnes à créer : $MISSING"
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
          || { echo "mise à jour des colonnes échouée: $(printf '%s' "$OUT" | head -2)" >&2; exit 1; }
        echo "colonnes ok : $(printf '%s' "$ORDER" | jq -r 'join(" | ")')"
      fi
    else echo "colonnes ok : $(printf '%s' "$ORDER" | jq -r 'join(" | ")')"; fi
    # 2. Priorité (nombre) et epic (liste), alimentés depuis les labels.
    if [ -n "$F_PRIO" ] && [ -z "$(printf '%s' "$M" | jq -r --arg n "$F_PRIO" '.fields.nodes[]|select(.name==$n)|.id')" ]; then
      echo "champ '$F_PRIO' à créer (nombre)"
      [ "$DRY" -eq 0 ] && gh api graphql -f query='mutation($p:ID!,$n:String!){
          createProjectV2Field(input:{projectId:$p,dataType:NUMBER,name:$n}){ projectV2Field{ ... on ProjectV2Field { id } } } }' \
        -f p="$PID" -f n="$F_PRIO" >/dev/null && echo "champ '$F_PRIO' créé"
    fi
    if [ -n "$F_EPIC" ] && [ -z "$(printf '%s' "$M" | jq -r --arg n "$F_EPIC" '.fields.nodes[]|select(.name==$n)|.id')" ]; then
      EPICS=$("$HERE/board.sh" --config "$CONFIG" list --json | jq -c '[.[].epic|select(.!=null)]|unique|map({name:.,color:"BLUE",description:""})')
      echo "champ '$F_EPIC' à créer (liste : $(printf '%s' "$EPICS" | jq -r 'map(.name)|join(", ")'))"
      if [ "$DRY" -eq 0 ]; then
        OUT=$(gql 'mutation($p:ID!,$n:String!,$o:[ProjectV2SingleSelectFieldOptionInput!]){
            createProjectV2Field(input:{projectId:$p,dataType:SINGLE_SELECT,name:$n,singleSelectOptions:$o}){
              projectV2Field{ ... on ProjectV2SingleSelectField { id } } } }' \
          "$(jq -n --arg p "$PID" --arg n "$F_EPIC" --argjson o "$EPICS" '{p: $p, n: $n, o: $o}')")
        printf '%s' "$OUT" | jq -e '.data.createProjectV2Field' >/dev/null 2>&1 \
          && echo "champ '$F_EPIC' créé" \
          || echo "⚠ champ '$F_EPIC' non créé: $(printf '%s' "$OUT" | head -2)" >&2
      fi
    fi
    [ "$DRY" -eq 0 ] && invalidate_meta
    echo "bootstrap projet terminé — $(printf '%s' "$M" | jq -r '.url')" ;;

  place)
    off && exit 0
    N="${1:?numéro issue requis}"; S="${2:?statut requis}"; shift 2
    WAIT=false; [ "${1:-}" = "--awaiting" ] && WAIT=true
    COL=$(column_of "$S" "$WAIT")
    [ -n "$COL" ] || { echo "aucune colonne pour le statut '$S'" >&2; exit 1; }
    place_one "$N" "$COL"; RC=$?
    case "$RC" in
      0) echo "#$N → $COL" ;;
      3|4) : ;;
      *) exit "$RC" ;;
    esac ;;

  column)
    off && exit 0
    N="${1:?numéro issue requis}"; COL="${2:?colonne requise}"
    place_one "$N" "$COL"; RC=$?
    case "$RC" in
      0) echo "#$N → $COL" ;;
      3|4) : ;;
      *) exit "$RC" ;;
    esac ;;

  sync)
    off && { echo "projection désactivée — rien à synchroniser"; exit 0; }
    DRY=0; JSON=0
    while [ $# -gt 0 ]; do case "$1" in
      --dry-run) DRY=1; shift ;; --json) JSON=1; shift ;;
      *) echo "usage: sync [--dry-run] [--json]" >&2; exit 2 ;;
    esac; done
    D=$(drift) || exit 1
    [ "$JSON" -eq 1 ] && { printf '%s\n' "$D"; exit 0; }
    NB=$(printf '%s' "$D" | jq 'length')
    [ "$NB" -eq 0 ] && { echo "projet à jour — aucune dérive"; exit 0; }
    printf '%s' "$D" | jq -r '.[]
      | "  \(.id) (#\(.number)) : "
      + (if .have == .want then (.also // "") else "\(.have) → \(.want)"
           + (if (.also // "") == "" then "" else "  [\(.also)]" end) end)'
    [ "$DRY" -eq 1 ] && { echo "— $NB carte(s) à replacer (dry-run)"; exit 0; }
    FAIL=0
    while IFS=$'\t' read -r n want prio epic; do
      place_one "$n" "$want" "$prio" "$epic" >/dev/null
      case "$?" in 0|3|4) ;; *) FAIL=$((FAIL+1)) ;; esac
    done < <(printf '%s' "$D" | jq -r '.[] | [.number, .want, (.priority // ""), (.epic // "")] | @tsv')
    [ "$FAIL" -eq 0 ] && echo "— $NB carte(s) replacée(s)" || { echo "— $NB carte(s), $FAIL échec(s)" >&2; exit 1; } ;;

  doctor)
    off && { echo "projection désactivée (.project.enabled=false)"; exit 0; }
    FAIL=0
    M=$(meta --fresh) || { echo "✗ projet inaccessible"; exit 1; }
    echo "✓ projet : $(printf '%s' "$M" | jq -r '.title') — $(printf '%s' "$M" | jq -r '.url')"
    for f in "$F_STATUS" "$F_PRIO" "$F_EPIC"; do
      [ -n "$f" ] || continue
      if [ -n "$(printf '%s' "$M" | jq -r --arg n "$f" '.fields.nodes[]|select(.name==$n)|.id')" ]
      then echo "✓ champ '$f'"; else echo "✗ champ '$f' absent — 'project.sh bootstrap'"; FAIL=1; fi
    done
    MISS=$(printf '%s' "$COLUMNS" | jq -r --argjson m "$(printf '%s' "$M" | jq -c --arg n "$F_STATUS" '[.fields.nodes[]|select(.name==$n)|.options[].name]')" \
      '[.[] | select(. as $c | ($m | index($c)) == null)] | unique | join(", ")')
    [ -n "$MISS" ] && { echo "✗ colonnes absentes : $MISS — 'project.sh bootstrap'"; FAIL=1; } \
                   || echo "✓ toutes les colonnes de la table existent"
    D=$(drift) && echo "$(printf '%s' "$D" | jq 'length') carte(s) en dérive — 'project.sh sync' répare" \
                || { echo "✗ dérive illisible"; FAIL=1; }
    exit "$FAIL" ;;

  fields)
    off && { echo "projection désactivée"; exit 0; }
    meta | jq -r '.fields.nodes[] | "\(.id)\t\(.name)\t\((.options // []) | map(.name) | join(" | "))"' | column -t -s $'\t' ;;

  ""|-h|--help|help) sed -n '2,25p' "$0" | sed 's/^# \{0,1\}//' ;;
  *) echo "commande inconnue: $cmd (voir: $0 --help)" >&2; exit 2 ;;
esac
