# Pratiques Twenty à reprendre plus tard (lot 3)

Notes locales, non commitées. Source : étude de twentyhq/twenty (2026-11-28).
Lots 1 et 2 implémentés sur main.

## Gouvernance — quand des contributeurs externes arrivent

1. **Chemins sensibles soumis à revue.**
   - Twenty exige l'approbation d'un mainteneur pour toute modification de `.github/`, `.claude/`, `CLAUDE.md`/`AGENTS.md` ou `.mcp.json` (`ci-sensitive-paths-approval.yaml`).
   - Chez Kleia :
     - un `CODEOWNERS` sur ces chemins ;
     - `required_pull_request_reviews` avec `require_code_owner_reviews: true` dans `.github/setup-branch-protection.sh`.
   - C'est la protection contre l'injection d'instructions dans les agents et contre les attaques de la chaîne d'approvisionnement.
2. **Modèles d'issue.**
   - Formulaires YAML dans `.github/ISSUE_TEMPLATE/` pour epic, ticket et bug.
   - Sections Epic / Acceptance criteria / Depends on / Blocks, labels posés automatiquement.
   - Twenty fournit un exemple rédigé dans chaque modèle.
3. **Fichiers d'hygiène OSS.**
   - `LICENSE` à la racine : il manque. Voir `licensing-plan.md`.
   - `SECURITY.md` : comment signaler une faille.
   - `CONTRIBUTING.md` à la racine, qui renvoie vers `docs/guide/contributing.md`.
   - Ranger les notes et les rapports QA qui traînent à la racine (`qa-report-*.md`, `sessions.md`…).
4. **Release.**
   - release-drafter, ou un changelog généré à partir des Conventional Commits.
   - Tags semver, et une version unique propagée à `build/config.yml` et `frontend/package.json`.
   - Signature et notarisation en CI.

## Écarté pour l'instant (à reconsidérer)

- Storybook + régression visuelle (Argos), e2e Playwright contre l'app Wails.
- Merge queue, passage automatique en brouillon des PR externes, bounties.
- Revue de PR assistée par des bots (qualité / sécurité / approbation automatique des petits changements).

## Réglages GitHub à activer (hors code)

- Repo settings → « Dependabot security updates » : actuellement **désactivé** (`gh api repos/EasyCraft888/kleia/automated-security-fixes`). Sans ce réglage, `.github/dependabot.yml` ne produit aucune PR de sécurité.
