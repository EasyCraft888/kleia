#!/usr/bin/env bash
# Projette le backlog markdown authored dans les issues GitHub.
#
#   sync-issues.sh [--config <f>] [--dry-run] [--only <id>] [--update-bodies]
#                  [--no-relink] [--throttle <s>]
#
# Sens unique, et c'est le point : le markdown (`docs/plan/backlog.md`) est la
# source de vérité du CONTENU (titre, description, epic, taille, « bloqué par ») ;
# les issues sont le TABLEAU (statut, assignee, fil). Ce script écrit dans les
# issues, JAMAIS dans le markdown.
#
# Idempotent : une tâche déjà rattachée à une issue (titre « <id> · … ») n'est
# pas recréée. Par défaut le corps d'une issue existante n'est pas réécrit —
# quelqu'un a pu l'enrichir depuis GitHub ; `--update-bodies` force la reprise
# depuis le markdown.
set -uo pipefail
# On se replace sur la racine du checkout qui porte CE script, jamais sur le
# répertoire courant : les commandes sont lancées aussi bien depuis le checkout
# principal que depuis le worktree d'une tâche (SKILL §7).
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 || { echo "pas un dépôt git: $ROOT" >&2; exit 2; }
cd "$ROOT" || exit 2
command -v jq >/dev/null 2>&1 || { echo "jq requis" >&2; exit 2; }
command -v gh >/dev/null 2>&1 || { echo "gh requis" >&2; exit 2; }

CONFIG=".claude/board.json"; DRY=0; UPDATE=0; ONLY=""; RELINK=1; THROTTLE=1
while [ $# -gt 0 ]; do
  case "$1" in
    --config) CONFIG="${2:?}"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    --only) ONLY="${2:?}"; shift 2 ;;
    --update-bodies) UPDATE=1; shift ;;
    --no-relink) RELINK=0; shift ;;
    --throttle) THROTTLE="${2:?}"; shift 2 ;;
    *) sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2 ;;
  esac
done
[ -f "$CONFIG" ] || { echo "config $CONFIG absente" >&2; exit 2; }

MD=$(jq -r '.backlogPath // "docs/plan/backlog.md"' "$CONFIG")
REPO=$(jq -r '.repo // empty' "$CONFIG")
L_STATUS=$(jq -r '.labels.status // "status:"' "$CONFIG")
L_EPIC=$(jq -r '.labels.epic // "epic:"' "$CONFIG")
L_SIZE=$(jq -r '.labels.size // "size:"' "$CONFIG")
L_MARK=$(jq -r '.labels.marker // "backlog"' "$CONFIG")
[ -f "$MD" ] || { echo "backlog markdown introuvable: $MD" >&2; exit 2; }
[ -n "$REPO" ] || REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)
[ -n "$REPO" ] || { echo "dépôt GitHub indéterminé (config .repo, ou 'gh repo view')" >&2; exit 2; }

WORK=$(mktemp -d) || exit 1
# SYNC_KEEP=1 conserve le dossier de travail (corps generes) pour inspection.
[ "${SYNC_KEEP:-0}" = "1" ] && echo "travail: $WORK" || trap 'rm -rf "$WORK"' EXIT

# --- 1. parse du markdown ------------------------------------------------------
# TSV: id, epic, title, size, done, deps ; le corps de chaque tâche part dans
# $WORK/<id>.md (le markdown ne rentre pas dans un champ TSV).
awk -v out="$WORK" '
function flush(   b, seg, ids, nl, lines, k) {
  if (id == "") return
  close(bodyfile)
  b = buf
  gsub(/\*\*/, "", b)
  deps = ""
  if (match(b, /[Bb]loqu[^ ]* par/)) {
    seg = substr(b, RSTART + RLENGTH)
    if (match(seg, /(\*|—|\n- |\n\n)/)) seg = substr(seg, 1, RSTART - 1)
    while (match(seg, /(D|T[0-9]|EV|FR|QP|OPS)-[0-9]+/)) {
      ids = substr(seg, RSTART, RLENGTH)
      seg = substr(seg, RSTART + RLENGTH)
      if (index("," deps ",", "," ids ",") == 0) deps = (deps == "" ? ids : deps "," ids)
    }
  }
  # la taille s ecrit de trois facons dans le markdown : « Taille : L » en fin
  # de bloc, « — L » en fin de ligne de titre, ou « — L » en fin de la derniere
  # ligne du bloc (forme inline, la plus frequente pour FR/QP/OPS).
  size = "-"
  if (match(b, /Taille : [SML]/)) size = substr(b, RSTART + RLENGTH - 1, 1)
  else {
    nl = split(buf, lines, "\n")
    for (k = nl; k >= 1; k--) {
      if (lines[k] ~ /(^|[ ])— [SML][ \t]*$/) { size = substr(lines[k], length(lines[k]), 1); break }
    }
  }
  done = (index(b, "FAIT") > 0) ? "1" : "0"
  if (deps == "") deps = "-"
  printf "%s\t%s\t%s\t%s\t%s\t%s\n", id, epic, title, size, done, deps
  id = ""; buf = ""
}
/^# E[0-9]+ / { flush(); epic = $2; next }
/^### (D|T[0-9]|EV|FR|QP|OPS)-[0-9]+ / {
  flush()
  id = $2
  bodyfile = out "/" id ".md"
  t = $0
  sub(/^### [^ ]+ [^ ]+ /, "", t)
  title_raw = t
  if (match(t, / — \*[Bb]loqu/)) t = substr(t, 1, RSTART - 1)
  if (match(t, / — \*bloque /)) t = substr(t, 1, RSTART - 1)
  sub(/ ✅.*$/, "", t)
  sub(/ — [SML]$/, "", t)
  gsub(/\*\*/, "", t)
  gsub(/`/, "", t)
  sub(/[[:space:]]+$/, "", t)
  title = t
  buf = $0 "\n"
  next
}
/^---$/ { flush(); next }
{ if (id != "") { buf = buf $0 "\n"; print $0 > (bodyfile) } }
END { flush() }
' "$MD" > "$WORK/index.tsv"

NB=$(awk 'END{print NR+0}' "$WORK/index.tsv")
[ "$NB" -gt 0 ] || { echo "aucune tâche parsée dans $MD" >&2; exit 1; }

# --- 2. index des issues existantes -------------------------------------------
# Une seule lecture : le titre « <id> · … » est le rattachement.
ISSUES=$(gh issue list --repo "$REPO" --state all --limit 1000 \
           --json number,title,state,labels 2>/dev/null) || {
  echo "gh issue list a échoué" >&2; exit 1; }
printf '%s\n' "$ISSUES" | jq -r '.[] | select(.title | test("^[A-Z]+[0-9]*-[0-9]+ · "))
  | "\(.title | split(" · ")[0])\t\(.number)\t\(.state)"' > "$WORK/existing.tsv"

echo "backlog: $NB tâches dans $MD · dépôt $REPO · $(awk 'END{print NR+0}' "$WORK/existing.tsv") issue(s) déjà rattachée(s)"

# --- 3. labels ----------------------------------------------------------------
ensure_label() { # ensure_label <nom> <couleur> <description>
  grep -qx "$1" "$WORK/labels.txt" 2>/dev/null && return 0
  [ "$DRY" -eq 1 ] && { echo "  [dry] label $1"; echo "$1" >> "$WORK/labels.txt"; return 0; }
  gh label create "$1" --repo "$REPO" --color "$2" --description "$3" --force >/dev/null 2>&1 \
    && echo "  label $1"
  echo "$1" >> "$WORK/labels.txt"
}
gh label list --repo "$REPO" --limit 200 --json name -q '.[].name' > "$WORK/labels.txt" 2>/dev/null || : > "$WORK/labels.txt"

ensure_label "$L_MARK"            "ededed" "Tâche du backlog QualiControl"
ensure_label "${L_STATUS}ready"      "0e8a16" "Prenable — aucun travail engagé"
ensure_label "${L_STATUS}inProgress" "fbca04" "En cours — assignée, branche en vol"
ensure_label "${L_STATUS}inReview"   "1d76db" "PR ouverte, en attente de merge"
ensure_label "${L_STATUS}blocked"    "b60205" "Bloquée — amont non satisfait ou cadrage en attente"
ensure_label "attente-humain"        "d93f0b" "Le cadrage attend une réponse humaine"
for s in S M L; do ensure_label "${L_SIZE}${s}" "c5def5" "Taille $s"; done
for p in 1 2 3 4 5; do ensure_label "${L_PRIORITY:-priority:}${p}" "f9d0c4" "Priorité $p (1 = la plus haute)"; done
cut -f2 "$WORK/index.tsv" | sort -u | while read -r e; do
  [ -n "$e" ] && ensure_label "${L_EPIC}${e}" "5319e7" "Epic $e"
done

# --- 4. création --------------------------------------------------------------
CREATED=0; SKIPPED=0; UPDATED=0; CLOSED=0
while IFS=$'\t' read -r id epic title size done deps; do
  [ -n "$id" ] || continue
  [ "$size" = "-" ] && size=""
  [ "$deps" = "-" ] && deps=""
  [ -n "$ONLY" ] && [ "$ONLY" != "$id" ] && continue

  NUM=$(awk -F'\t' -v i="$id" '$1 == i {print $2; exit}' "$WORK/existing.tsv")
  BODYFILE="$WORK/$id.body"
  {
    printf '<!-- backlog: id=%s epic=%s size=%s deps=%s -->\n\n' \
      "$id" "$epic" "${size:-?}" "$deps"
    [ -f "$WORK/$id.md" ] && sed -e '/./,$!d' "$WORK/$id.md" | awk 'BEGIN{n=0} {l[n++]=$0} END{while(n>0 && l[n-1]=="") n--; for(i=0;i<n;i++) print l[i]}'
    printf '\n---\n'
    if [ -n "$deps" ]; then printf 'Bloqué par : %s\n' "$deps"; else printf 'Bloqué par : aucune dépendance\n'; fi
    printf 'Contenu authored : `%s` §%s — édité à la main, cette issue en est la projection.\n' "$MD" "$id"
  } > "$BODYFILE"

  LABELS="$L_MARK,${L_EPIC}${epic}"
  [ -n "$size" ] && LABELS="$LABELS,${L_SIZE}${size}"
  [ "$done" = "1" ] || LABELS="$LABELS,${L_STATUS}ready"

  if [ -z "$NUM" ]; then
    if [ "$DRY" -eq 1 ]; then
      echo "  [dry] créer  $id · $title  [$LABELS]$([ "$done" = 1 ] && echo ' (à fermer)')"
      CREATED=$((CREATED+1)); continue
    fi
    URL=$(gh issue create --repo "$REPO" --title "$id · $title" \
            --body-file "$BODYFILE" --label "$LABELS" 2>&1) || {
      echo "  ✗ $id — création échouée: $URL" >&2; continue; }
    NUM="${URL##*/}"
    echo "  + #$NUM  $id · $title"
    CREATED=$((CREATED+1))
    printf '%s\t%s\topen\n' "$id" "$NUM" >> "$WORK/existing.tsv"
    if [ "$done" = "1" ]; then
      gh issue close "$NUM" --repo "$REPO" --reason completed \
        --comment "Marquée ✅ FAIT dans \`$MD\` au moment de la migration du backlog." >/dev/null 2>&1 \
        && { echo "    → fermée (déjà FAIT dans le markdown)"; CLOSED=$((CLOSED+1)); }
    fi
    sleep "$THROTTLE"
  else
    if [ "$UPDATE" -eq 1 ]; then
      [ "$DRY" -eq 1 ] && { echo "  [dry] corps  #$NUM $id"; UPDATED=$((UPDATED+1)); continue; }
      gh issue edit "$NUM" --repo "$REPO" --body-file "$BODYFILE" >/dev/null 2>&1 \
        && { echo "  ~ #$NUM  $id (corps repris du markdown)"; UPDATED=$((UPDATED+1)); sleep "$THROTTLE"; }
    else
      SKIPPED=$((SKIPPED+1))
    fi
  fi
done < "$WORK/index.tsv"

# --- 5. relink : « Bloqué par : T0-1 » -> « Bloqué par : #12 (T0-1) » ----------
# Second passage, parce qu'au moment de créer une issue on ne connaît pas encore
# le numéro de ses amonts. Les ids restent la source machine (marqueur `deps=`) ;
# les numéros ne sont que le rendu lisible et le lien croisé côté GitHub.
if [ "$RELINK" -eq 1 ]; then
  echo "relink des dépendances…"
  while IFS=$'\t' read -r id epic title size done deps; do
    [ -n "$id" ] || continue
    [ "$deps" = "-" ] && continue
    [ -n "$deps" ] || continue
    [ -n "$ONLY" ] && [ "$ONLY" != "$id" ] && continue
    NUM=$(awk -F'\t' -v i="$id" '$1 == i {print $2; exit}' "$WORK/existing.tsv")
    [ -n "$NUM" ] || continue
    RENDER=""
    OK=1
    IFS=',' read -ra DD <<< "$deps"
    for d in "${DD[@]}"; do
      DN=$(awk -F'\t' -v i="$d" '$1 == i {print $2; exit}' "$WORK/existing.tsv")
      [ -n "$DN" ] || { OK=0; break; }
      RENDER="${RENDER:+$RENDER · }#$DN ($d)"
    done
    [ "$OK" -eq 1 ] || { echo "  ⚠ $id — amont sans issue ($deps), lien laissé en ids"; continue; }
    BODY=$(gh issue view "$NUM" --repo "$REPO" --json body -q .body 2>/dev/null) || continue
    case "$BODY" in *"Bloqué par : $RENDER"*) continue ;; esac
    NEW=$(printf '%s' "$BODY" | sed -E "s|^Bloqué par : .*$|Bloqué par : $RENDER|")
    [ "$NEW" = "$BODY" ] && continue
    if [ "$DRY" -eq 1 ]; then echo "  [dry] #$NUM $id → Bloqué par : $RENDER"; continue; fi
    printf '%s' "$NEW" | gh issue edit "$NUM" --repo "$REPO" --body-file - >/dev/null 2>&1 \
      && echo "  ↳ #$NUM $id → $RENDER"
    sleep "$THROTTLE"
  done < "$WORK/index.tsv"
fi

echo
echo "sync: $CREATED créée(s), $CLOSED fermée(s), $UPDATED corps repris, $SKIPPED inchangée(s)"
[ "$DRY" -eq 1 ] && echo "(--dry-run : rien n'a été écrit)"
exit 0
