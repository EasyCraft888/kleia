# CLAUDE.md — QualiControl

Moteur **générique** de gestion de certifications, event-driven, avec analyse
de preuves par LLM. Première configuration : Qualiopi (RNQ, organismes de
formation FR). Qualiopi est un template, PAS le produit : aucune clé de
certification en dur dans le code runtime, jamais.

## Avant tout

Lire `.context/README.md` puis `.context/01-decisions.md`. Le dossier
`.context/` est la source de vérité du design (schémas validés, catalogue de
48 événements, tables, ports). **Toute implémentation qui s'écarte d'un
artefact `.context` doit soit s'aligner, soit mettre à jour l'artefact ET
`01-decisions.md` avec la raison — dans le même commit.**

## Méthode de travail : tranches verticales + TDD de la tranche

C'est la règle de travail n°1 (détail : `.context/10-monorepo-structure.md` §9,
D-10 dans `01-decisions.md`).

- Chaque incrément est une **tranche verticale** : un flux métier de bout en
  bout qui traverse toutes les couches (contrôleur → use case → ports →
  infra → worker → events → DB). Jamais de couche horizontale construite en
  avance, jamais de "sprint repositories", jamais de code "pour plus tard".
- **TDD (D-10)** : rouge → vert → refactor, **un comportement à la fois**.
  Le test rouge est le plus extérieur encore branchable (E2E de tranche si
  le tuyau HTTP/DB existe, sinon use case + fakes `ports/testing`, sinon
  domaine pur). On n'ajoute une méthode de port que quand ce test la
  réclame. Interdit : écrire d'abord tous les tests d'une couche.
- **Definition of Done d'une tranche** : test E2E vert (HTTP → worker → DB)
  + chaîne d'events visible dans le log avec `correlation_id` + rien de
  spéculatif. L'E2E s'écrit tôt (rouge) et passe à la fin.
- Les interfaces de `packages/ports` s'étendent au fil des tranches : ajouter
  une méthode quand une tranche en a besoin est normal ; en ajouter dix
  d'avance ne l'est pas.
- Ordre : T0 scaffold → T1 upload/conversion/outbox/dispatcher → T2 template/
  projet/recompute → T3 attache/qualification → T4 analyse/revue →
  T5 invalidation/cache → T6 temporel/budget.
- Une tranche qui révèle un défaut de design : corriger le design et
  l'artefact `.context` AVANT de continuer.

## Stack

pnpm workspaces · NestJS (apps/api REST + apps/worker standalone) · BullMQ +
Redis · Drizzle + Postgres (Neon) — **Postgres seul, JSONB pour le
non-structuré, pas de NoSQL** · React + Vite + TS (apps/web, apps/backoffice) — **fronts feature-based**
  (par capacité métier, jamais par type de fichier ; cf. `.context/10-monorepo-structure.md` §7)
· S3 Cloudflare R2 · Vercel AI SDK (`generateObject`) derrière le port
`LlmClient` · @firecrawl/anydoc (version épinglée) derrière `DocumentConverter`.

## Architecture (résumé exécutoire)

Clean architecture simplifiée : contrôleurs → use cases (services NestJS) →
**ports** (interfaces) ← **infra** (adapters). Détail :
`.context/10-monorepo-structure.md`, interfaces : `.context/50-ports.ts`.

- `packages/domain` : pur (zéro IO, zéro NestJS, horloge injectée).
- `packages/infra` : le SEUL endroit qui importe drizzle-orm, bullmq, ai,
  @aws-sdk, @firecrawl/anydoc. Règle lintée (eslint-plugin-boundaries).
- Tokens d'injection = classes abstraites (jamais de strings/Symbols).
- Entités riches seulement quand une décision engage plusieurs objets + le
  snapshot : `CertificationProject`, `EvidenceItem` (machine à états), évaluateurs
  de conditions/suffisance (partagés serveur/client).
- **Fronts feature-based** (`apps/web`, `apps/backoffice`) : une feature =
  UI + hooks + API + routes. Pas de `src/components|hooks|pages` fourre-tout.
  Détail : `.context/10-monorepo-structure.md` §7, décision dans
  `01-decisions.md` §Architecture.

## Invariants non négociables

1. **State + event dans la même transaction Postgres** (port `UnitOfWork`,
   `tx.events.append`). Jamais d'écriture d'état sans son event, jamais
   d'event en fire-and-forget. Une table `events` = log + outbox.
2. **Généricité du runtime** : aucun `switch` sur une clé de certification,
   d'exigence ou d'élément de preuve. Le runtime lit le snapshot, point. Le
   spécifique vit dans : templates (data), prompts (fichiers), registry de
   validateurs (code générique configuré).
3. **Statuts dérivés** : exigences et certification sont des projections
   (recompute), jamais écrits à la main. Seul l'élément de preuve a une
   machine à états, et ses transitions passent par `EvidenceItem.transition()`.
4. **Périmètre LLM** : `assembleEvidenceContext` est l'UNIQUE chemin de code qui
   construit un contexte LLM — documents liés + dataTypes accordés au projet,
   rien d'autre. Provenance complète (hashes, prompt, modèle, coût) sur
   chaque verdict.
5. **Human-in-the-loop** : un verdict négatif n'est jamais final sans humain.
   Politiques `always` | `onAnomaly`, pas de `never`. Symétriquement, un
   humain peut toujours **attester** un élément sans contenu analysable
   (`evidence.attested`, `expected → conform | anomaly`, zéro LLM) — sinon scans,
   conversions échouées et exigences non documentaires sont des culs-de-sac.
   **Attestée ≠ vérifiée** : la readiness les compte séparément, toujours.
6. **Prompts versionnés** : fichiers du repo + `prompts.lock.json`. Modifier
   un corps sans bump de version = build cassé (corruption du cache de
   verdicts). Aucun prompt en base, aucune modification à chaud.
7. **Pas d'eval dynamique** : les validateurs custom sont un registry de code
   versionné, référencé par clé, config validée au boot.
8. **Idempotence des jobs** : `jobId` déterministe (`<handler>:<eventId>`,
   `analyze:<evidenceItemId>`), coalescence par delay, handlers qui relisent
   l'état frais (les events signalent, l'état fait foi).
9. **Tenancy** : `workspace_id` partout, garde applicative dans les
   repositories. Jamais de requête cross-workspace hors backoffice.
10. **Coûts LLM bornés** : cache de verdicts (clé contentHash/dataHash/
    validator/config/promptVersion/model), budget par projet avec attente
    explicite — jamais d'arrêt silencieux, jamais de troncature silencieuse.

## RGPD (contraintes de code)

- Provider LLM = EU **sous DPA** (config env), open source ou propriétaire —
  la contrainte est juridique, pas idéologique. Ne jamais brancher un endpoint
  hors DPA/EU, même "pour tester" : le corpus d'éval est pseudonymisé, donc
  encore de la donnée personnelle.
- Anonymisation MVP = regex (emails, tél, IBAN, NIR, dates de naissance) ;
  les noms propres ne sont PAS couverts → les evidenceTypes nominatifs restent
  `humanReview: always`. Ne pas prétendre le contraire dans l'UI.
- Pas de table de correspondance d'anonymisation persistée.

## Conventions

- Code : identifiants en anglais ; ne pas traduire les refs officielles dans
  les templates (`ref: "Indicateur 1"` reste tel quel).
- **i18n chrome (D-9)** : `apps/web` **et** `apps/backoffice` bilingues FR
  (défaut) + EN dès T0-1 ; catalogues par feature, kit `t()` dans
  `shared/i18n` de chaque app, zéro string chrome en dur. Contenu métier
  (snapshot, LLM, refs, JSON authored) : langue d'origine, pas une clé i18n.
  Une `locale` par user `better-auth`. Détail : `01-decisions.md` §i18n chrome.
- **Vocabulaire figé (D-1, cf. `01-decisions.md`)** — trois niveaux, trois
  mots, jamais d'amalgame : `RequirementGroup` (ex-critère) → `Requirement`
  (l'exigence du référentiel, ex-indicateur) → `EvidenceType` / `EvidenceItem`
  (le type d'élément de preuve attendu, et son instance projet qui porte la
  machine à états) → la **preuve** proprement dite, la matière :
  `DocumentVersion`, `DataRecord`, acte d'attestation. En français :
  « exigence », « élément de preuve », « preuve ». L'UI peut abréger en
  « preuve » ; les docs et le code, non.
- Commentaires et docs : français.
- Events : `domaine.objet.action` au participe passé (`created`, `completed`).
  Un ordre est un job, pas un event. Nouveau type d'event ⇒ mise à jour de
  `.context/31-events.catalog.md` dans le même commit.
- Zod à toutes les frontières : DTO (contracts), payloads JSONB, configs de
  validateurs, sorties LLM.
- Tests (D-10) : TDD de la tranche. Domaine en unitaire pur (fakes de
  `ports/testing`) ; chaque tranche a son E2E, écrit tôt, vert à la fin ;
  jamais de mock de Drizzle dans un test de use case (fake du port, pas de
  l'ORM). Hors TDD : prompts/évals, JSON de templates, migrations Drizzle,
  pixels UI.
- **Les E2E tournent sur une certification FICTIVE, jamais sur Qualiopi** :
  c'est ce qui rend l'invariant n°2 vérifiable mécaniquement — une clé
  Qualiopi qui fuit dans le runtime casse le test. Qualiopi garde ses propres
  tests de template, mais n'est pas le juge de l'architecture.

## Hors scope (ne pas implémenter, même si "ce serait facile")

Génération de documents, offre NDA, page web RNQ, OCR/scans (PDF natifs
seulement au MVP — le jour venu, un adapter `DocumentConverter`, jamais un
module OCR maison), extraction structurée par documentType (le markdown est
l'interface), scoring pondéré et seuils statistiques (hors frontière de
généricité), connecteurs (aucun au MVP — mécanique `data.record.changed`
prête, implémentations plus tard), RLS Postgres (plus tard), feature flags
(abandonné : kill switch env uniquement), CQRS/event sourcing/microservices.

## Commandes attendues (cibles à maintenir)

```bash
pnpm install
pnpm dev              # compose (postgres + redis) + api + worker + web + backoffice
pnpm test             # unitaires
pnpm test:e2e         # tranches verticales
pnpm lint             # inclut la règle de frontières
pnpm eval --prompt <promptKey>   # harness LLM (packages/evals)
pnpm db:migrate       # drizzle-kit
```
