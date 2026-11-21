#!/usr/bin/env bash
# Protège la branche main : fusion uniquement par pull request, avec la CI au
# vert (statut « ci-ok », qui agrège lint, tests et build sur les trois
# systèmes). À lancer une fois, par un administrateur du dépôt.
#
# Usage : .github/setup-branch-protection.sh <propriétaire/dépôt>
set -euo pipefail

repo="${1:?usage: $0 <propriétaire/dépôt>}"

gh api --method PUT "repos/${repo}/branches/main/protection" --input - <<'JSON'
{
  "required_status_checks": { "strict": true, "checks": [{ "context": "ci-ok" }] },
  "enforce_admins": true,
  "required_pull_request_reviews": null,
  "restrictions": null,
  "allow_force_pushes": false,
  "allow_deletions": false
}
JSON

echo "Branche main protégée sur ${repo} : la CI doit passer avant toute fusion."
