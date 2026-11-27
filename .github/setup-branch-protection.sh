#!/usr/bin/env bash
# Protects the main branch: merge only through a pull request, with CI green
# (the "ci-ok" status, which aggregates lint, tests and build on the three
# operating systems, plus the docs build). Admins are not enforced: a
# repository admin may still push directly to main. Run once, by a repository
# admin, when the repository opens to outside contributions.
#
# Usage: .github/setup-branch-protection.sh <owner/repo>
set -euo pipefail

repo="${1:?usage: $0 <owner/repo>}"

gh api --method PUT "repos/${repo}/branches/main/protection" --input - <<'JSON'
{
  "required_status_checks": { "strict": true, "checks": [{ "context": "ci-ok" }] },
  "enforce_admins": false,
  "required_pull_request_reviews": null,
  "restrictions": null,
  "allow_force_pushes": false,
  "allow_deletions": false
}
JSON

echo "Branch main protected on ${repo}: CI must pass before any merge."
