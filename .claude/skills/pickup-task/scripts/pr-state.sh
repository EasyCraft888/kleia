#!/usr/bin/env bash
# State of the PR tied to a task or a branch, as JSON, for reconciliation.
# Usage: pr-state.sh --task T0-2 | --branch feat/... | --pr 42
#
# The board is made of issues, but an issue does not know its PR until it
# is opened: this script finds the PR by the task id present in the
# branch name or the title. It is reconciliation's safety net when
# `Closes #N` did not close the issue (stacked PR, forgotten keyword, rewritten title).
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

ALL=$(gh pr list --state all --limit 200 --json "$FIELDS" 2>/dev/null) || { emit_none "gh pr list failed"; exit 0; }

if [ "$MODE" = branch ]; then
  echo "$ALL" | jq --arg b "$NEEDLE" 'map(select(.headRefName == $b)) | if length == 0 then {found:false,reason:"no PR on this branch"} else (.[0] + {found:true}) end'
else
  # the id is expected in the branch name or the title, surrounded by non-alphanumerics
  # (otherwise T1-1 would catch T1-10); the two channels are redundant on purpose.
  echo "$ALL" | jq --arg t "$NEEDLE" '
    ("(^|[^a-z0-9])" + ($t | gsub("-"; "\\-")) + "([^0-9]|$)") as $re
    | map(select(((.headRefName | ascii_downcase) | test($re)) or ((.title | ascii_downcase) | test($re))))
    | if length == 0 then {found:false,reason:"no PR references this task"}
      elif length > 1 then {found:true,ambiguous:true,candidates:map({number,url,headRefName,state,mergedAt})}
      else (.[0] + {found:true}) end'
fi
