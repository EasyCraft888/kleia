#!/usr/bin/env bash
# État de la PR associée à une tâche ou une branche, en JSON, pour la réconciliation.
# Usage: pr-state.sh --task T0-2 | --branch feat/... | --pr 42
#
# Le tableau est fait d'issues, mais l'issue ne connaît pas sa PR tant qu'elle
# n'est pas ouverte : ce script retrouve la PR par l'id de tâche présent dans le
# nom de branche ou le titre. C'est le filet de la réconciliation quand le
# `Closes #N` n'a pas fermé l'issue (PR empilée, mot-clé oublié, titre réécrit).
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
{ cd "$ROOT" && git rev-parse --git-dir >/dev/null 2>&1; } || { echo '{"error":"not a git repo"}'; exit 1; }

FIELDS='number,state,isDraft,mergedAt,mergeCommit,headRefName,headRefOid,baseRefName,url,title,reviewDecision,statusCheckRollup'
emit_none() { printf '{"found":false,"reason":"%s"}\n' "$1"; }

case "${1:-}" in
  --pr)     gh pr view "${2:?}" --json "$FIELDS" 2>/dev/null || emit_none "pr introuvable"; exit 0 ;;
  --branch) NEEDLE="${2:?}"; MODE=branch ;;
  --task)   NEEDLE="$(echo "${2:?}" | tr '[:upper:]' '[:lower:]')"; MODE=task ;;
  *) echo "usage: pr-state.sh --task <id> | --branch <name> | --pr <number>" >&2; exit 2 ;;
esac

ALL=$(gh pr list --state all --limit 200 --json "$FIELDS" 2>/dev/null) || { emit_none "gh pr list a échoué"; exit 0; }

if [ "$MODE" = branch ]; then
  echo "$ALL" | jq --arg b "$NEEDLE" 'map(select(.headRefName == $b)) | if length == 0 then {found:false,reason:"aucune PR sur cette branche"} else (.[0] + {found:true}) end'
else
  # l'id est attendu dans le nom de branche ou le titre, entouré de non-alphanumériques
  # (sinon T1-1 attraperait T1-10) ; les deux canaux sont redondants à dessein.
  echo "$ALL" | jq --arg t "$NEEDLE" '
    ("(^|[^a-z0-9])" + ($t | gsub("-"; "\\-")) + "([^0-9]|$)") as $re
    | map(select(((.headRefName | ascii_downcase) | test($re)) or ((.title | ascii_downcase) | test($re))))
    | if length == 0 then {found:false,reason:"aucune PR ne référence cette tâche"}
      elif length > 1 then {found:true,ambiguous:true,candidates:map({number,url,headRefName,state,mergedAt})}
      else (.[0] + {found:true}) end'
fi
