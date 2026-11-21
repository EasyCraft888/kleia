# .context — Design de référence QualiControl

Artefacts issus de la phase de conception (août 2026). C'est la source de
vérité du design : toute implémentation qui s'en écarte doit soit s'aligner,
soit mettre à jour l'artefact ET `01-decisions.md` avec la raison.

## Ordre de lecture

| # | Fichier | Quoi |
|---|---------|------|
| 01 | `01-decisions.md` | **Commencer ici.** Journal des décisions actées + points en suspens |
| 02 | `02-cadrage-generalisation.md` | Cadrage d'août 2026 : dé-risquage LLM/corpus, généralisation dictée par ISO 14001, DoD de T2 |
| 10 | `10-monorepo-structure.md` | Arborescence, règle des dépendances, wiring NestJS, use cases, entités riches, **fronts feature-based** (§7) |
| 20 | `20-template-schema.ts` | Schéma zod du template (authored/resolved) **v0.4**, moteur de conditions, suffisance, `resolveTemplate()` — **l'API centrale du système** |
| 21 | `21-core-datatypes.catalog.ts` | Catalogue core (customer, product, sale, delivery, entity-identity) |
| 22 | `22-qualiopi.template.excerpt.json` | Extrait Qualiopi au format authored (4 exigences) — le test de validité du format. Textes `[À VÉRIFIER]` |
| 30 | `30-runtime.design.md` | Moteur de monitoring : outbox, dispatcher, machines à états, invalidation, coûts, périmètre LLM |
| 31 | `31-events.catalog.md` | 48 événements, 3 bounded contexts, workflows W1/P1-P6 |
| 32 | `32-runtime-schema.drizzle.ts` | Tables Postgres (17) : events, éléments de preuve, épinglage, cache de verdicts, budget |
| 40 | `40-llm-evidence-analysis.validator.ts` | LE validateur LLM : config, prompts versionnés, sortie structurée, anti-injection, anonymisation, évals |
| 50 | `50-ports.ts` | Toutes les interfaces d'inversion de dépendance (contenu cible de `packages/ports`) |

## Statut des fichiers TS/JSON

Les `.ts` typecheckent en strict et les schémas ont été validés par des tests
aller-retour + négatifs (l'extrait Qualiopi passe la chaîne
authored → resolve → snapshot ; les refs cassées sont détectées). Ce sont des
**specs exécutables** : à éclater dans les packages du monorepo
(`packages/template-schema`, `packages/ports`, `packages/infra/drizzle`...),
pas à importer depuis ce dossier.
