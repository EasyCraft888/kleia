# QualiControl — Structure du monorepo & architecture applicative — v0

Clean architecture **simplifiée et adaptée à NestJS** : contrôleurs → services
(nos use cases) → ports (interfaces) ← adapters (implémentations). L'inversion
de dépendance est la règle centrale : **un service ne connaît jamais Drizzle,
BullMQ, le AI SDK, S3 ou anydoc** — uniquement des interfaces du package
`ports`. On ne se marie avec rien.

---

## 1. Arborescence

```
qualicontrol/
├─ pnpm-workspace.yaml
├─ tsconfig.base.json
├─ apps/
│  ├─ api/                    # NestJS HTTP : contrôleurs REST, auth, DTO
│  │  └─ src/modules/<ctx>/   #   controllers/ + usecases/ (services)
│  ├─ worker/                 # NestJS standalone : dispatcher, handlers, schedulers
│  │  └─ src/handlers/<ctx>/  #   un handler = un use case déclenché par event/job
│  ├─ web/                    # React + Vite + TS — **feature-based** (app clients)
│  └─ backoffice/             # React + Vite + TS — **feature-based** (admin, authoring, revues)
├─ packages/
│  ├─ template-schema/        # schéma authored/resolved + catalogue core + resolveTemplate
│  ├─ domain/                 # entités riches + moteur pur (zéro IO, zéro NestJS)
│  ├─ ports/                  # TOUTES les interfaces (repos, queue, events, llm, storage...)
│  ├─ infra/                  # adapters : config/, drizzle/, bullmq/, s3/, llm/, anydoc/
│  ├─ contracts/              # DTO zod partagés API ↔ fronts (source de vérité des types)
│  ├─ prompts/                # prompts versionnés + prompts.lock.json + test CI
│  └─ evals/                  # jeux d'éval annotés + CLI `pnpm eval`
```

Nommage npm (D-11) : chaque app et package est `@qualicontrol/<dirname>`
(`@qualicontrol/domain`, `@qualicontrol/web`, …). Imports internes :
`workspace:*`. Root : `qualicontrol` (private).

## 2. La règle des dépendances (la seule qui compte)

```
        contracts ◀────────────────── web / backoffice
            ▲
   api / worker ──▶ ports ◀── infra
            │         ▲
            └──▶ domain ──▶ template-schema
```

- `domain` ne dépend de **rien** (sauf `template-schema` et zod). Pas de
  NestJS, pas d'IO, pas de `Date.now()` sauvage (l'horloge est un paramètre).
  → testable en unitaire pur, à la milliseconde.
- `ports` : interfaces + types. Dépend de `domain` (pour typer les entités
  échangées), jamais d'une lib d'infra.
- `infra` : implémente `ports`. C'est le SEUL package qui importe drizzle-orm,
  bullmq, ai, @aws-sdk, @firecrawl/anydoc. Un changement de techno = un
  nouveau dossier dans infra + un changement de wiring, zéro ligne ailleurs.
- `apps` : orchestrent. Les use cases (services NestJS) injectent des ports
  par token ; les modules NestJS font le binding token → adapter.
- **Interdit** : `domain` ou `ports` qui importe `infra` ; un use case qui
  importe un adapter ; un contrôleur qui touche un repository. Lint rule
  (eslint-plugin-boundaries) dès le jour 1 — la règle non outillée meurt.

### Forme exécutable (T0-2)

Le graphe ci-dessus est encodé dans `eslint.config.mjs` — c'est lui qui fait
foi, ce paragraphe le résume :

| Élément | n'importe, du monorepo, que |
|---|---|
| `template-schema` | *(rien)* |
| `domain` | `template-schema` |
| `ports` | `domain`, `template-schema` |
| `contracts` | `template-schema` |
| `infra` | `ports`, `domain`, `template-schema` |
| `prompts` | `template-schema` |
| `evals` | `prompts`, `domain`, `ports`, `infra`, `template-schema` |
| `web`, `backoffice` | `contracts`, `domain`, `template-schema` |
| `api`, `worker` | tous les packages, aucune autre app |

Plus deux interdits transverses : les libs d'infra (drizzle, bullmq, ai,
@aws-sdk, @firecrawl/anydoc, pg, ioredis) hors de `infra`, et NestJS dans un
paquet pur (`domain`, `ports`, `template-schema`, `contracts`).

Deux points de mécanique qui expliquent la config :

- tout import `@qualicontrol/*` est **décrit comme externe**
  (`boundaries/flag-as-external`), résolvable ou non. Une dépendance interdite
  est justement une dépendance absente du `package.json`, donc invisible d'un
  résolveur : la classer par son nom de paquet est la seule lecture stable ;
- l'élément couvre `<paquet>/src` **en entier**, `src/index.ts` compris. Un
  motif en `src/**/*` laisse passer les fichiers de premier niveau — c'est-à-dire
  les points d'entrée, ceux qui importent le plus.

La règle est elle-même testée : `scripts/lint-guard.mjs` relit des fixtures
`*.lint-fixture.ts(x)` — violations volontaires et contre-exemples légitimes —
et vérifie que chacune produit (ou non) l'erreur attendue. Ces fichiers sont
exclus de `pnpm lint` et de `pnpm typecheck`, et tournent dans `pnpm lint`.
Étendre le graphe (nouvelle tranche, nouveau paquet) = une ligne de policy
**et** une fixture.

Pas encore outillé, faute de code à contraindre : « un use case qui importe un
adapter » et « un contrôleur qui touche un repository » — ces frontières
intra-app arrivent avec T1, quand `apps/api/src/modules/<ctx>/` existera.

## 3. Services = use cases

Un service = un cas d'usage nommé métier, une méthode publique `execute()`.
Le pattern transactionnel (state + event, l'invariant du système) passe par
le port `UnitOfWork` :

```ts
@Injectable()
export class AttachDocumentToProject {
  constructor(
    private readonly uow: UnitOfWork,          // token = classe abstraite
    private readonly clock: Clock,
  ) {}

  async execute(cmd: { projectId: string; documentId: string; actor: Actor }) {
    return this.uow.run(async (tx) => {
      const project = await tx.projects.getById(cmd.projectId);      // entité riche
      const doc = await tx.documents.getById(cmd.documentId);
      project.assertCanAttach(doc);                                  // règles → domain
      await tx.attachments.create({ ...cmd, attachedAt: this.clock.now() });
      tx.events.append({                                             // MÊME transaction
        type: "project.document.attached",
        workspaceId: project.workspaceId,
        projectId: project.id,
        actor: cmd.actor,
        payload: { documentId: doc.id },
      });
    });
  }
}
```

Le contrôleur valide le DTO (zod de `contracts`), appelle le use case, mappe
la réponse. Rien d'autre. Les handlers du worker sont des use cases au même
format, déclenchés par un job au lieu d'une requête HTTP — beaucoup sont
**partagés** (le même `RequestEvidenceAnalysis` est appelé par l'API en manuel
et par le résolveur d'invalidation).

## 4. Entités riches (`domain`) — quand et lesquelles

Règle : une entité devient riche quand une décision engage **plusieurs objets
et le snapshot**. Sinon, les records Drizzle suffisent (pas de dogme).

- **`CertificationProject`** (agrégat) : charge le snapshot ; évalue
  l'applicabilité (moteur de conditions) ; calcule le diff de evidence_items
  sur changement de scoping ; évalue la suffisance → statuts d'exigences
  (le recompute EST une méthode de cette entité — pur, déterministe).
- **`EvidenceItem`** : la machine à états. `transition(to, cause)` est le seul
  chemin de changement de statut ; toute transition illégale throw. Résout
  les fenêtres temporelles en dates.
- **`ConditionEvaluator` / `SufficiencyEvaluator`** : le moteur de règles JSON,
  partagé serveur/client (publié aussi via `contracts` pour le formulaire
  de scoping réactif).
- **Validators** (registry) : `domain` porte le contrat + le registry ;
  l'implémentation LLM vit dans `infra/llm` derrière le port `LlmClient`
  (le validateur est du code générique, l'appel modèle est de l'infra).

## 5. Wiring NestJS (tokens sans ficelles)

Les tokens sont des **classes abstraites** (pas de strings, pas de Symbols à
maintenir) — elles servent à la fois de type et de token d'injection :

```ts
// ports
export abstract class Clock { abstract now(): Date; }

// infra
export class SystemClock implements Clock { now() { return new Date(); } }

// module NestJS
providers: [
  { provide: Clock, useClass: SystemClock },
  { provide: UnitOfWork, useClass: DrizzleUnitOfWork },
  { provide: JobQueue, useClass: BullmqJobQueue },      // ← le mariage BullMQ est ICI et nulle part ailleurs
  { provide: LlmClient, useClass: AiSdkLlmClient },
  { provide: DocumentConverter, useClass: AnydocConverter }, // kill switch env ici aussi
]
```

Les tests unitaires instancient les use cases avec des fakes en mémoire
(`InMemoryUnitOfWork`, `FakeClock`, `RecordingJobQueue`) — fournis par
`ports/testing`, sans NestJS.

## 6. Le worker : dispatcher + handlers, tous derrière les ports

- Le **dispatcher** (boucle SKIP LOCKED) ne connaît que `EventStore` (port)
  et `JobQueue` (port). BullMQ n'apparaît que dans `infra/bullmq`.
- La **carte de souscriptions** (event type → noms de handlers) est de la
  **donnée déclarative** dans le worker (`subscriptions.ts`) — pas de scan
  magique de décorateurs : lisible, diffable, testable.
- Un handler implémente `JobHandler` (port) : `{ queue, name, handle(payload,
  ctx) }`. Le runtime BullMQ (workers, concurrency, retries, DLQ) est
  configuré dans `infra/bullmq` à partir d'une config déclarative par queue
  (`convert`, `analyze`, `recompute`, `housekeeping`).
- Si demain BullMQ déplaît (ou qu'on veut pg-boss pour supprimer Redis) :
  on réimplémente `JobQueue` + le runtime, les handlers ne bougent pas d'une
  ligne.

## 7. Fronts — feature-based, pas par type de fichier

`web` et `backoffice` sont organisés **par capacité métier**. Ce n'est pas
une préférence de style : un front découpé en `components/` + `hooks/` +
`pages/` devient illisible dès la deuxième tranche FR, et mélange les
bounded contexts (workspace vs projet) que D-6 vient de séparer.

```
apps/web/src/
├─ app/                               # shell : router, providers, layout
│  ├─ locales/{fr,en}.ts              # chrome du shell uniquement (D-9)
│  └─ i18n.ts                         # compose les dictionnaires des features montées
├─ shared/
│  └─ i18n/                           # kit : Locale, t(), provider — AUCUN catalogue
└─ features/
   ├─ auth/                           # FR-2
   ├─ documents/                      # FR-3 (lake)
   ├─ project-scoping/                # FR-4
   ├─ evidence-checklist/             # FR-5
   ├─ review-inbox/                   # FR-6
   └─ notifications/                  # D-8 (cloche, préférences)
      ├─ index.ts
      ├─ routes.tsx
      ├─ api.ts                       # appels via contracts
      ├─ ui/
      ├─ hooks/
      └─ locales/{fr,en}.ts           # clés de CETTE capacité
```

`apps/backoffice/src/` : **même découpage** feature-based (`app/` / `shared/` /
`features/`) **et même i18n chrome** (D-9) : `app/locales/{fr,en}.ts`,
`shared/i18n`, `features/<capacité>/locales/{fr,en}.ts`. Kit dupliqué, pas
de `packages/i18n`.

Règles :
- une feature **possède** son UI, ses hooks, ses appels API, ses routes ;
- `shared/` n'est pas un tiroir : si ça a un métier, ça vit dans la feature ;
- une feature **possède** ses chaînes UI ; `shared/i18n` n'en contient aucune ;
  `app/i18n.ts` est le seul assembleur ;
- `en` a la même forme que `fr` (`satisfies`) — une clé manquante casse
  `pnpm typecheck` ;
- une chaîne de chrome en dur dans du JSX casse `pnpm lint`
  (`react/jsx-no-literals`, T0-2). Les attributs ne sont pas contraints ; un
  nombre affiché passe par une expression, son format dépendant de la locale ;
- interdiction d'un axe primaire par type (`src/components/`, `src/hooks/`,
  `src/pages/`, `src/services/`, `src/i18n/`) ;
- le contenu du snapshot (`label`, `text`, `ref`) s'affiche tel quel : ce
  n'est pas une clé i18n ;
- ce n'est **pas** des feature flags (explicitement hors scope).

Consommation API : client typé depuis `contracts` (zod → types partagés ;
pas d'OpenAPI codegen au MVP). Le formulaire de scoping et la prévisualisation
de template importent `ConditionEvaluator` et les schémas de `template-schema`
directement (même code que le serveur — cohérence garantie).

## 9. Stratégie d'implémentation : tranches verticales, toujours

**On ne construit jamais une couche horizontale en avance.** Pas de "semaine
repositories", pas de "sprint infra", pas de CRUD généré en masse. Chaque
incrément est une **tranche verticale** : un flux métier de bout en bout qui
traverse TOUTES les couches (contrôleur → use case → ports → infra → worker →
events → DB) et se termine par un test E2E qui prouve la traversée. C'est le
seul moyen de valider l'architecture (UoW transactionnel, outbox, dispatcher,
ports) sur du réel plutôt que sur des suppositions — une erreur de design se
paie à la tranche 1, pas au mois 3.

Règles :
- une tranche = un flux nommé métier, démontrable, avec sa Definition of Done :
  **test E2E vert (HTTP → worker → DB) + chaîne d'events visible dans le log
  avec `correlation_id` + zéro code écrit "pour plus tard"** ;
- **TDD de la tranche (D-10)** : pour le prochain comportement du flux, (1)
  écrire le test qui échoue — le plus extérieur encore branchable ; (2) le
  minimum de code pour le faire passer ; (3) refactorer ; (4) recommencer.
  Interdit d'écrire d'abord la suite de tests d'une couche (repos,
  controllers, composants) — c'est le sprint horizontal ci-dessus. T0 n'a
  pas d'E2E métier : ses tests sont les garde-fous (boundaries, i18n
  `satisfies`, `jsx-no-literals`) ;
- **les E2E tournent sur une certification fictive, jamais sur Qualiopi** : la
  généricité (invariant n°2) cesse d'être une discipline à respecter pour
  devenir une propriété vérifiée mécaniquement — une clé Qualiopi qui fuit
  dans le runtime casse le test. Le template de test est en plus libre
  d'exhiber les cas tordus que Qualiopi n'a pas ;
- chaque port n'est implémenté que quand une tranche en a besoin, avec les
  seules méthodes que la tranche exige (les interfaces de `ports` s'étendent
  au fil des tranches — c'est prévu) ;
- si une tranche révèle un défaut de design, on corrige le design ET l'artefact
  `.context` correspondant avant de continuer.

Ordre des tranches (chacune s'appuie sur la précédente) :

| # | Tranche | Traverse | Preuve E2E |
|---|---------|----------|------------|
| T0 | Scaffold minimal (workspaces pnpm, lint boundaries, CI, compose pg+redis) | — | build + lint verts (seule étape non verticale, volontairement squelettique) |
| T1 | **Upload → stockage → conversion anydoc → event log → dispatcher** | api, UoW/outbox, S3, worker, BullMQ | upload d'un PDF ⇒ markdown en base + chaîne `document.uploaded → conversion.completed` corrélée |
| T2 | **Publication template + création de projet** (resolve, snapshot, instanciation, recompute, attestation humaine) | template-schema, domain (applicabilité, suffisance) | créer un projet depuis un **template fictif non-Qualiopi** ⇒ checklist d'éléments de preuve + readiness ventilée ; un élément `kind: attestation` satisfait sans LLM (`readiness.attested`) et une anomalie gradée (`readiness.byAnomalySeverity`), sans qu'aucune clé de référentiel n'existe dans le runtime |
| T3 | **Attache + qualification LLM + liens** (+ review "confirmer le type") | périmètre, LlmClient, review_tasks | attacher un doc ⇒ lien proposé/créé selon confiance |
| T4 | **Analyse + verdict + citations + revue humaine** | validateur, provenance, machine à états | un élément de preuve passe `conform` de bout en bout, verdict ancré et audité |
| T5 | **Invalidation + coalescence + cache de verdicts** | résolveur, fan-out P4 | modifier la raison sociale ⇒ éléments `stale` ⇒ ré-analyses coalescées, cache prouvé |
| T6 | **Temporel + budget** | scheduler, LlmBudget | fenêtre atteinte ⇒ `evidence.activated` ; plafond ⇒ attente explicite |

Ensuite : backoffice authoring (skills IA), gate d'évals CI, fronts complets —
même discipline, une tranche à la fois.

## 10. Ce qu'on ne fait PAS (dette assumée, dans le bon sens)

- Pas de CQRS complet, pas de bus de commandes, pas de mediator : un use case
  est une classe injectée, appelée directement.
- Pas d'event sourcing : l'état est la vérité, le log est signal + audit.
- Pas de microservices : api + worker partagent les packages, se déploient
  séparément, point.
- Pas de générateur de code ni de méta-framework maison : NestJS + pnpm
  workspaces + la règle des dépendances lintée suffisent.
