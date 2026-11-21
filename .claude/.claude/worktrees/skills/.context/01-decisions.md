# QualiControl — Journal des décisions (design, août 2026)

Décisions actées pendant la phase de conception. Ce fichier est la mémoire :
ne pas re-débattre sans nouvelle information ; le mettre à jour quand une
décision change (avec la raison).

## Produit & scope

- **Le produit est un moteur générique de gestion de certifications.**
  Qualiopi est la PREMIÈRE configuration, pas le produit. Aucune clé Qualiopi
  dans le code runtime, jamais.
- MVP = **préparation à l'audit initial + maintien** (phase surveillance).
  Le système reste générique sur les échéances (alertes possibles, pas de
  logique de cycle codée en dur).
- HORS SCOPE (abandonnés explicitement) : génération de documents ("legacy"),
  offre NDA, page web conforme RNQ.
- Cibles : OF mono/multi-sites + consultants. Un consultant n'est PAS un
  tenant : il est **invité** dans un workspace par un admin, puis sur des
  projets spécifiques si besoin.

## Vocabulaire du domaine (D-1 — tranché le 2026-08-24)

Trois niveaux, trois mots, jamais d'amalgame. Tranché **avant** la première
migration et le premier event, parce qu'après c'était une refonte.

| Niveau | Code | Français | Ce que c'est |
|---|---|---|---|
| Regroupement | `RequirementGroup` | groupe d'exigences | chapitre du référentiel (Qualiopi affiche « Critère 1 » via `ref`) |
| **Exigence** | `Requirement` | exigence | ce que la norme demande : `text`, `applicability`, `sufficiency` |
| **Élément de preuve** | `EvidenceType` (template) / `EvidenceItem` (runtime) | élément de preuve | ce qu'il faut fournir pour satisfaire l'exigence — `kind: document \| data \| url \| attestation`. **Porte la machine à états** |
| Matière | `DocumentVersion`, `DataRecord`, acte d'attestation | preuve, pièce | ce qui remplit l'élément |

Ce que le renommage a coûté : `criterion → requirementGroup`,
`indicator → requirement` (et `indicator.requirementText → requirement.text`),
`proofType → evidenceType`, `proof_instances → evidence_items`,
`proof.* → evidence.*` (12 events), `indicator.status.changed →
requirement.status.changed`, `Proof → EvidenceItem`, `assembleProofContext →
assembleEvidenceContext`, `llm.proof-analysis → llm.evidence-analysis`,
`sufficiency: { proof } → { evidence }`. Dommage collatéral traité :
`dataBinding.role: "evidence"` devenait ambigu → renommé **`"subject"`** (les
enregistrements *sont* le sujet de la validation, par opposition à `"context"`).

**Pourquoi `proof_instances` n'était pas une preuve.** Ses statuts sont
`inactive`, `expected`, `obsolete`, `not_applicable` : un document n'est jamais
« attendu » ni « non applicable », une exigence si. Elle porte `activeFrom`,
`expiresAt`, `occurrence`, `recurrence` — la forme d'une obligation, pas d'un
artefact. Et `proof_document_links` la reliait à *N* versions de documents : si
la ligne était la preuve, cette table n'aurait aucun sens. La preuve est au bout
du lien. `kind: attestation` sous un objet nommé `Proof` sonnait faux pour cette
raison exacte.

**Pourquoi `Evidence` et pas `Proof` au niveau de l'objet tracké.** ISO 19011
définit la preuve d'audit comme « enregistrements, **énoncés de faits** ou
autres informations pertinents pour les critères d'audit et vérifiables » : un
entretien, une observation terrain et une donnée typée y sont déjà. Le mot ne
s'étire pas pour accueillir `kind: attestation`, il le contenait.

**Pourquoi `indicator → requirement`.** `indicator.requirementText` disait déjà
où le mot voulait aller. Accessoirement `critère`/`indicateur` est du
vocabulaire Qualiopi : le laisser dans un moteur générique contredisait
l'invariant n°2. Les référentiels gardent leur affichage via `ref` — c'est à ça
qu'il sert.

**Écarté : `Requirement` pour l'objet tracké**, avec `indicator` conservé
au-dessus. Aurait fait porter le mot « exigence » à la pièce à fournir alors que
l'exigence réelle est un cran plus haut, et laissé le vocabulaire Qualiopi dans
le moteur.

L'UI française peut abréger `EvidenceItem` en « preuve » ; les docs et le code,
non — c'est précisément l'amalgame qu'on vient de payer pour supprimer.

## Stack

- NestJS 11 (API REST + worker standalone ; boot à T0-3), BullMQ + Redis,
  pnpm workspaces, React 19 + Vite 6 + TypeScript 5.7 (web + backoffice,
  **feature-based**), Drizzle + **Postgres seul (Neon)**, S3 Cloudflare R2,
  VPS Hostinger. Node 22, pnpm ≥9 piné par `packageManager`.
  Détail toolchain : D-11.
- **Pas de NoSQL** : le cœur est relationnel/contraint, le non-structuré va
  en JSONB validé par zod à l'écriture. Un seul système à opérer.
- Conversion documents → markdown : **@firecrawl/anydoc** (Rust, bindings
  Node). Version épinglée + tests de non-régression sur documents de
  référence à chaque bump. Kill switch par variable d'env
  (`DOCUMENT_CONVERTER=anydoc|none`) derrière le port `DocumentConverter` —
  PAS de système de feature flags (idée abordée puis abandonnée), pas de
  fallback dégradé silencieux : off = blocage explicite + review_task.
- MVP documents : **PDF natifs seulement** (pas d'OCR/scans — viendra avec
  un VLM EU derrière le même pipeline).

## LLM

- **Endpoint LLM en EU couvert par un DPA** — open source *ou* propriétaire
  (OVH AI Endpoints, Scaleway, Mistral...). Révision d'août 2026 : la
  contrainte « open source » était une habitude, pas une exigence ; la seule
  contrainte dure est juridique (EU + DPA). Le choix se fait **par éval, pas
  par principe**. DeepSeek via API officielle reste écarté : données en Chine,
  indéfendable RGPD pour le marché FR (preuves = données personnelles
  d'apprenants).
- Corollaire : le harness d'éval est **paramétré par modèle dès le départ**
  (`pnpm eval --prompt <key> --model <id>`, résultats comparables entre
  providers). Changer de modèle en production n'est pas gratuit pour autant :
  `model` fait partie de la clé du cache de verdicts (cache intégralement
  réinvalidé, donc re-facturé) et la baseline d'éval est par modèle.
- SDK : **Vercel AI SDK** (`generateObject`), Genkit écarté. Le tout derrière
  le port `LlmClient` (une seule méthode : génération structurée zod,
  temperature 0, pas d'outils, pas de streaming).
- **Human-in-the-loop obligatoire** : le LLM détecte des anomalies, un
  verdict négatif n'est jamais final sans humain. Deux politiques seulement :
  `always` | `onAnomaly` (pas de `never`).
- Anonymisation MVP = regex (emails, tél, IBAN, NIR, dates de naissance),
  PAS les noms propres (NER plus tard). Tant que cette limite existe :
  evidenceTypes nominatifs = `humanReview: always` ou DPA provider.

## Templates (moteur de configuration)

- Config as data (JSON), moteur de règles JSON (`Condition`) + générateur de
  formulaires. Deux formats : **authored** (refs `core.*` autorisées) et
  **resolved** (snapshot auto-suffisant). `resolveTemplate()` au moment de
  la publication.
- **Snapshot figé à la création du projet** (templateKey + version + contenu
  résolu en JSONB). Migrations inter-versions = outillage assisté, plus tard.
- Mapping élément de preuve ↔ exigence défini **dans le template** (pas
  ajustable par projet). La suffisance porte des overrides conditionnels
  (ex. nouvel entrant → éléments d'engagement au lieu d'exécution).
- Custom code de validation = **registry versionné dans le repo**, référencé
  par clé. JAMAIS d'eval dynamique.
- **Frontière de généricité (écrite, donc opposable)** : moteur de
  certifications à **conformité par exigence**, satisfaites par des preuves
  documentaires, des données typées ou une **attestation humaine**, combinées
  en ET/OU conditionnel, avec gradation optionnelle des écarts. **Hors
  périmètre** : scoring pondéré, seuils statistiques sur cohortes, jury.
  « Générique » sans frontière écrite est une promesse infinie — et l'infini
  est une usine à gaz. Cette ligne est le critère pour refuser une demande.
- **Certification n°2 = ISO 14001** (expertise interne : Grégoire, ancien
  auditeur). Elle dicte la généralisation plutôt que l'inverse : on ne
  généralise pas avant d'avoir un second cas réel. Ce qu'elle a imposé
  (schéma v0.4) :
  - `evidenceType.kind += "attestation"` — sur une norme de système de
    management, l'entretien et l'observation terrain sont des preuves de
    premier rang qui ne seront **jamais** des documents ;
  - `meta.nonConformitySeverities` — échelle d'écarts déclarée par le
    référentiel (majeure/mineure/observation), que Qualiopi réclamait déjà
    (`nonConformityNotes`). Aucune de ces clés n'existe dans le runtime.
- **NON retenu : nœud de comptage `{ atLeast: n, of: [...] }`** dans
  `SufficiencyExpr`. Seule Qualibat le justifiait (compter N références de
  chantiers ≥ X €) ; Qualibat écartée, plus aucun cas réel ne le demande, et
  le garder serait exactement la généralisation-sans-second-cas qu'on
  s'interdit. **Déclencheur de réouverture** : la première certification à
  comptage de pièces. Coût à ce moment-là : un membre d'union dans
  `sufficiencySchema` + un cas dans le recompute.
- **Le scoring pondéré, s'il revient un jour, ne touche PAS le validateur.**
  Un score est une agrégation entre exigences : il vit dans `SufficiencyExpr`,
  dans le `recompute` et dans l'agrégation de certification. Le croire « petit
  ajout au moteur de validation » mènerait à sous-estimer son coût — et les
  snapshots étant figés, il impose une version de schéma et un recompute qui
  sait lire les deux formes.
- L'UI de config cible des consultants non-devs : édition **assistée par IA
  (skills)** produisant des patchs JSON — le schéma zod est la barrière, peu
  importe qui édite.
- **Catalogue core de dataTypes** (`core.customer`, `core.product`,
  `core.sale`, `core.delivery`, `core.entity-identity`) : les templates
  référencent + étendent (`extraFields`). Les mappings de connecteurs se
  déclarent côté workspace (offre) indépendamment des templates (demande).

## Runtime (moteur de monitoring)

- **Invariant n°1 : state + event dans la même transaction Postgres**
  (outbox). Events écrits par la couche applicative, jamais par des triggers.
  Une seule table `events` = log + outbox (`dispatched_at`).
- 3 bounded contexts : **Configuration** (authoring), **Workspace** (les
  faits : documents, données, membres), **Certification** (les jugements :
  qualifications, verdicts, statuts). Couplage unidirectionnel
  Workspace → Certification via 4 events ⚡.
- Statuts d'exigences/certification : **projections dérivées**, jamais
  écrites à la main, reconstructibles depuis le log. Seul l'élément de preuve
  a une machine à états.
- **Attestation humaine : transition `expected → conform | anomaly`** via
  l'event `evidence.attested`, sans validateur ni LLM. Sans elle, tout élément
  sans contenu analysable (scan non convertible, conversion en échec, exigence
  non documentaire : entretien, observation, locaux) est un **cul-de-sac
  définitif** — `expected` à vie, exigence `pending` à vie, aucune action
  utilisateur possible, puisque la seule entrée humaine dans la machine était
  `pending_review`, inatteignable sans analyse préalable. L'API n'écrit
  toujours pas le statut : c'est le handler qui transitionne.
- **Garde-fou : attestée ≠ vérifiée.** La readiness est ventilée
  (`attested`, `byAnomalySeverity`), jamais réduite à un pourcentage. Sans
  cette séparation, l'utilisateur coche sa checklist en vert tout seul et
  arrive à l'audit rassuré à tort — le mode d'échec exact contre lequel
  `anomalyRecall` est censé protéger.
- **OCR : un adapter derrière `DocumentConverter`, pas un module.** Le jour où
  les scans entrent au périmètre, c'est un second adapter (VLM EU) : même
  port, même queue `convert`, même event, même markdown en sortie. Pas de
  moteur d'OCR maison (TensorFlow n'en est pas un), pas de sous-système
  parallèle ; le bridage du parallélisme est déjà la config de concurrency par
  queue. Reste hors MVP.
- **Pas d'extraction structurée par documentType.** Le markdown est
  l'interface, la sortie du validateur est déjà une structure zod ancrée par
  citations. Une seconde passe d'extraction ajouterait deux prompts, deux
  caches, deux budgets, un schéma à écrire par documentType — et surtout des
  extractions **fausses silencieuses** (JSON valide au sens zod, faux au sens
  métier, sans ancrage vérifiable). **Déclencheur de réouverture** : les
  contrôles croisés entre pièces (cohérence de dates, de durées, d'identités),
  qu'aucun verdict par élément isolé ne peut produire.
- Invalidation **dérivée** des liens déclarés (acceptedDocumentTypes,
  dataBindings) ; `invalidationRules` explicites réservées aux cas
  transverses. Descente = invalidation (coûte du LLM) ; remontée = recompute
  (gratuit).
- Coûts LLM bornés par construction : coalescence (delay 60 s,
  jobId=analyze:{evidenceItemId}), **cache de verdicts** clé
  (contentHash, dataHash, validator, configHash, promptVersion, model),
  budget par projet avec mise en attente explicite (jamais d'arrêt
  silencieux).
- **Périmètre d'accès** : un projet ne voit rien du lake par défaut.
  Documents = attache explicite ; dataTypes entity = grants
  **auto-affichés-révocables** à la création (décision : pas de consentement
  case par case). `assembleEvidenceContext` = point de passage UNIQUE de toute
  construction de contexte LLM. Verdicts épinglés sur hashes (provenance).
- Backfill à la création de projet = **proposition sur métadonnées**, jamais
  de lecture de contenu avant attache humaine.

## Prompts & évals

- Prompts = fichiers du repo, frontmatter `version`, `prompts.lock.json`
  vérifié en CI (changement de corps sans bump = build cassé). Pas de
  prompts en base, pas de modification à chaud.
- Verdicts ancrés : citations exactes vérifiées mécaniquement (quote ∉
  markdown ⇒ confidence 0 ⇒ revue). Anti-injection : document = donnée,
  zéro outil côté LLM, heuristique de motifs, revue humaine en dernier
  ressort.
- Harness : cas annotés issus des missions Romain. **Métrique reine :
  anomalyRecall** (une anomalie manquée = client non conforme rassuré à tort).
  Gate CI : merge bloqué sous la baseline (3 runs T=0, vote majoritaire).
- **Format d'un cas** : verdict attendu **+ citation exacte** qui le justifie,
  prise sur la version pseudonymisée. Sans citation attendue, l'ancrage — la
  seule défense vérifiable mécaniquement contre hallucination et injection —
  n'est pas testable : un modèle qui a raison par hasard passerait le gate.
- **Le corpus est pseudonymisé, pas anonymisé** (choix assumé) : remplacer les
  noms ne fait pas sortir du RGPD tant que raison sociale, intitulé de
  formation, dates et lieu restent des quasi-identifiants (considérant 26).
  Conséquences acceptées : accord écrit des OF requis, tag « OF source » par
  cas pour le droit à l'effacement, et **benchmarks limités aux endpoints sous
  DPA** (envoyer le corpus = transfert de données personnelles).
- **Stockage : bucket R2 privé, jamais en clair dans git.** L'historique git
  est irréversible (clones, forks) ; R2 est déjà dans la stack, révocable et
  purgeable. Le repo ne contient que le harness ; corpus, annotations et
  citations attendues vivent dans le bucket, téléchargés par la CI via
  credentials.
- **Aucune baseline `anomalyRecall` n'est encore chiffrée** — cf. « En
  suspens ». Risque assumé en connaissance de cause.

## Architecture applicative

- Clean architecture simplifiée NestJS : contrôleurs → use cases (services)
  → **ports** (interfaces) ← infra (adapters). Tokens = classes abstraites.
- `domain` pur (zéro IO/NestJS) ; entités riches sélectives :
  `CertificationProject` (applicabilité, diff scoping, recompute),
  `EvidenceItem` (machine à états), évaluateurs de conditions partagés serveur/client.
- Règle des dépendances **lintée** (eslint-plugin-boundaries) dès le jour 1.
- BullMQ/AI SDK/Drizzle/anydoc/S3 importés UNIQUEMENT dans `packages/infra`.
- Multi-tenancy : `workspace_id` partout + garde applicative dans les
  repositories. RLS = défense en profondeur, plus tard.
- Connecteurs : lecture seule, cron + webhooks. AUCUN codé au MVP (Dendreo
  identifié comme le plus rentable, à garder en tête).
- Pas de : CQRS complet, event sourcing, microservices, mediator, feature
  flags (kill switch env uniquement — sans rapport avec l'organisation
  **feature-based** des fronts, ci-dessous).
- **Fronts feature-based, toujours** (`apps/web` et `apps/backoffice`).
  L'axe primaire est la capacité métier (`features/auth`, `features/documents`,
  `features/review-inbox`…), pas le type de fichier. Interdit : un `src/components/`,
  `src/hooks/`, `src/pages/` ou `src/services/` fourre-tout. `shared/` n'accueille
  que ce qui n'a pas de propriétaire métier (kit UI, client HTTP, kit i18n).
  Détail et arbre : `10-monorepo-structure.md` §7. i18n chrome : D-9.

## Monorepo & toolchain (D-11 — tranché le 2026-08-24)

Tranché à T0-1 : le repo s'appelle `kali`, le produit s'appelle QualiControl
— sans décision de nommage, chaque package.json invente un scope.

**Scope npm.** Apps et packages : `@qualicontrol/<dirname>`. Root `name` :
`qualicontrol` (private). QualiControl est le produit ; `kali` n'est que le
remote git. Imports internes : `workspace:*`.

**Profondeur T0-1.** `apps/web` et `apps/backoffice` : shell Vite+React
feature-based + kit i18n (D-9), zéro feature métier. `apps/api`,
`apps/worker` et les 7 packages : `src/index.ts` + tsconfig, pas de NestJS.
Boot Nest + `pnpm dev` api/worker = T0-3.

**Test runner.** Vitest dès T0-1. `pnpm test` = unitaires. Un smoke
`t("app.title")` par front (défaut FR). La parité `en satisfies typeof fr`
reste un garde-fou `typecheck`. Pas de Jest à côté.

**Versions.** Node 22 ; pnpm ≥9 piné par `packageManager` ; TypeScript 5.7
`strict` + `noUncheckedIndexedAccess` (pas `exactOptionalPropertyTypes`) ;
React 19 ; Vite 6 ; NestJS 11 (installé à T0-3).

## Environnement local & config (D-12 — tranché le 2026-08-24)

Tranché à T0-3 : `.context` ne disait nulle part où vit la configuration
d'environnement, et deux apps doivent valider le même `.env`.

**Config d'environnement dans `packages/infra/src/config/`**, pas de
`packages/config`. Le schéma zod et le loader `loadEnv()` décrivent les
systèmes externes : c'est la définition d'`infra` (§2), et les apps ont déjà
le droit d'importer `infra` pour leur wiring. Un 8e package aurait coûté
l'arborescence §1 et la config de frontières pour zéro capacité de plus. Le
loader reste une **fonction pure** (zéro NestJS) : il se teste sans conteneur
d'injection. Pas de token `AppConfig` tant qu'aucun adapter ne l'injecte — il
naîtra en T0-4, en classe abstraite.

**Fail-fast sur la forme, jamais sur la disponibilité.** `loadEnv()` valide la
présence et la forme des variables (`NODE_ENV`, `DATABASE_URL`, `REDIS_URL`,
`API_PORT` à T0-3) et refuse le boot en nommant **toutes** les variables
fautives d'un coup — une seule à la fois, ce sont quatre redémarrages pour
quatre oublis. Aucun ping pg/redis au démarrage : cela fabriquerait des clients
d'infra qu'aucun adapter n'utilise (§9). La disponibilité se constate au premier
accès réel, tranche par tranche. Chaque tranche ajoute ses propres clés.

**`GET /health` sur `apps/api` dès T0-3, liveness pure.** 200 + corps constant,
aucune sonde pg/redis, aucun DTO dans `contracts` : c'est le témoin mécanique de
« `pnpm dev` démarre » (D-10 : le test le plus extérieur encore branchable est
HTTP dès que le tuyau existe). Le worker n'ouvre **pas** de port par symétrie —
sans consommateur ce serait spéculatif ; il se vérifie par la création puis la
fermeture de son contexte Nest standalone. La readiness (dépendances réellement
jointes) est une décision d'exploitation distincte, plus tard.

**`pnpm dev` démarre le compose puis les quatre apps** (api, worker, web,
backoffice), avec un script ciblé par app et `dev:infra` pour le compose seul.
Sans compose automatique, l'échec typique n'est pas « Docker n'est pas lancé »
mais un `ECONNREFUSED` dans un log entrelacé. La ligne des « Commandes
attendues » de `CLAUDE.md` est alignée : elle datait d'avant D-9, qui a mis
`apps/backoffice` à parité.

## i18n chrome (D-9 — tranché le 2026-08-24, amendé le 2026-08-24)

Tranché avant T0-1 : sans convention à la naissance, FR-2…FR-8 écrivent du
français en dur et on ne rattrape pas.

**Produit.** `apps/web` **et** `apps/backoffice` sont bilingues FR (défaut) +
EN dès T0-1. On traduit le **chrome** (boutons, nav, empty states, inbox,
readiness ventilée, gabarits d'e-mails/notifs, chrome d'authoring et
d'exploitation) et le formatage (`Intl` à la locale UI). On ne traduit
**pas** le contenu métier : `label` / `text` / `ref` du snapshot, labels du
catalogue `core.*`, findings et résumés LLM, noms de fichiers et saisies,
JSON authored. Un écran mélange chrome EN et texte Qualiopi FR : c'est
voulu. Pas de `labels: { fr, en }` dans le schéma v0.4.

**Qui choisit.** Préférence **utilisateur**, pas workspace, pas application.
Un user `better-auth` a une `locale`. Résolution : valeur persistée →
`navigator.language` ∩ {`fr`,`en`} → `fr`. Pas de sélecteur sur le login.
Switch FR | EN dans le chrome connecté : **web = FR-2**, **backoffice =
FR-7** (shell `app/`, pas la feature d'authoring). T0-1 pose le tuyau sur
les deux apps (smoke `t('app.title')`, `localStorage`) sans switcher.

**Archi.** Identique sur les deux apps : catalogues par feature
(`features/<capacité>/locales/{fr,en}.ts`), chrome du shell dans
`app/locales/`, kit `t()` dans `shared/i18n` de **chaque** app — zéro lib,
zéro `packages/i18n`, zéro `src/i18n/` fourre-tout. `en satisfies typeof fr`.
T0→premier persist = `localStorage` ; FR-2 et FR-7 écrivent le même champ
`locale` sur le user `better-auth` (pas d'event, pas de table parmi les 17).
T0-2 : `jsx-no-literals` sur web ET backoffice. Mails (D-8) : même frontière,
plus tard.

Écarté : backoffice FR-only ; locale par app ; lib i18n pour deux locales
chrome ; langue de workspace.

## Inbox, identité, notifications (D-6, D-7, D-8 — tranché le 2026-08-24)

Tranché avant FR-2 / FR-6 / T6-2, parce que l'auth et le bruit « jamais
d'arrêt silencieux » fuient dans tout le reste si on les invente en chemin.

**D-6 — Deux files liées, alignées sur les bounded contexts.** File
workspace = faits à réparer (`document.conversion.failed`). File projet =
jugements en attente (`review.requested`, `document.qualification.failed`,
`evidence.analysis.failed`). Un event workspace ⚡ se répercute par projet
en *pointeur*, pas en fusion des files. Une notif n'est pas une tâche : la
conversion KO reste une tâche workspace, plus une notif si l'utilisateur
l'a cochée. Les events sans tâche humaine (`workspace.member.invited` côté
inbox, `project.created`, etc.) n'entrent dans aucune file.

**D-7 — `better-auth`, self-hosted, sessions dans notre Postgres.**
Magic link + Google + Microsoft (OIDC). L'identité (qui est cet email) est
le seul job d'auth. L'autorisation (workspace, rôle, invitation consultant,
grant projet) reste dans le domaine : events `workspace.member.*`,
`project.member.granted`. T1 garde un acteur stubbé ; le branchement est
FR-2. Écarté : Auth0/Clerk (tiers sur des emails d'OF, double des invitations
déjà modélisées), Keycloak (surdimensionné), JWT maison.

**D-8 — Contexte Notifications, in scope.** Deux canaux : in-app (SSE) et
e-mail. Préférences utilisateur par type notifiable × canal (in-app, e-mail,
les deux, aucun). Mails transactionnels (magic link, invitation) : pas
d'opt-out, hors registre métier.

Décréter qu'un event notifie = **une ligne** dans un registre déclaratif
`notificationPolicies` (même geste que la carte de souscriptions du
dispatcher). Le handler `notify` est dérivé de ce registre : relit l'état,
résout l'audience, applique les préférences, écrit la notif + SSE et/ou
enqueue le mail. Pas de `notify()` dans les handlers métier, pas de
métadonnée sur le catalogue d'events. Catalogue MVP fermé, élargi type par
type :

| `on` (event) | `type` |
|---|---|
| `document.conversion.failed` | `conversion_failed` |
| `review.requested` | `review_requested` |
| `project.llm_budget.exceeded` | `llm_budget_exceeded` |
| `evidence.activated` | `evidence_expected` |
| `workspace.member.invited` | `member_invited` |

Le reste du catalogue ne notifie personne. Page backoffice (FR-8) : budget,
profondeur DLQ, jobs `*.failed` — exploitation, pas un troisième canal
utilisateur. Webhook : plus tard.

## Stratégie d'implémentation

- **Tranches verticales, toujours** : chaque incrément traverse toutes les
  couches (contrôleur → use case → ports → infra → worker → events → DB) et
  se termine par un test E2E. Jamais de couche horizontale construite en
  avance ; les ports s'étendent au fil des tranches. Ordre : T1 upload→
  conversion→outbox→dispatcher, T2 template→projet→instanciation→recompute,
  T3 attache→qualification, T4 analyse→revue, T5 invalidation→cache,
  T6 temporel→budget. Détail : `10-monorepo-structure.md` §9.
- **TDD de la tranche (D-10 — 2026-08-24).** Rouge → vert → refactor, **un
  comportement à la fois**, jamais une couche. Outside-in borné : le test
  rouge est le plus extérieur encore branchable (E2E de tranche si HTTP/DB
  existe, sinon use case + fakes `ports/testing`, sinon domaine pur). On
  n'ajoute une méthode de port que quand ce test la réclame. La DoD reste
  l'E2E vert sur certif fictive + chaîne `correlation_id` ; l'E2E s'écrit tôt
  et passe à la fin. Interdit : « tous les tests des repos / controllers
  avant le code » — c'est le sprint horizontal du §9. Hors TDD (autre vérif) :
  prompts/évals (EV-*), JSON de templates, migrations Drizzle (on teste le
  comportement), pixels UI. Pas de gate couverture ni de job CI « rouge
  d'abord » : l'ordre est une discipline de session.
- Une tranche qui révèle un défaut de design corrige le design ET l'artefact
  `.context` correspondant avant de continuer.
- **Les tests E2E des tranches tournent sur une certification FICTIVE, pas sur
  Qualiopi.** Deux effets, tous deux gratuits : l'invariant de généricité
  cesse d'être une discipline que quelqu'un doit respecter pour devenir une
  propriété **vérifiée mécaniquement** (une clé Qualiopi qui fuit dans le
  runtime casse l'E2E, personne n'a besoin de relire le code) ; et le template
  de test est libre d'exhiber les cas tordus que Qualiopi n'a pas
  (applicabilité imbriquée, override de suffisance, élément partagé entre deux
  exigences, `kind: attestation`, écarts gradués). Qualiopi reste le template
  de référence produit avec ses propres tests, mais n'est plus le juge de
  l'architecture.
- **Pas de seconde certification commerciale avant que Qualiopi tienne
  debout.** ISO 14001 sert à prouver la généricité (un template, des tests),
  pas à ouvrir un second marché : un second marché voudrait dire un second
  corpus annoté, une seconde baseline d'éval et un second segment à démarcher.

## En suspens (à trancher, ne bloque pas le démarrage)

- Textes officiels des exigences Qualiopi : à faire valider mot à mot par
  Romain (guide de lecture) — marqués `[À VÉRIFIER]` dans l'extrait.
- Choix du modèle LLM par défaut : via le CLI d'éval dès la première suite
  annotée.
- **Baseline `anomalyRecall` : aucun seuil chiffré, aucun plan B.** Branche
  laissée ouverte en connaissance de cause. Si aucun modèle sous DPA ne tient
  la barre, le produit se découvre à T4 comme une aide à la préparation et non
  un juge — après plusieurs semaines de code. À fixer dès la première suite
  annotée, avec le repositionnement écrit d'avance.
- **Accord écrit des OF** pour l'usage de leurs documents comme corpus : non
  obtenu. Bloque la constitution légale du corpus, donc tout benchmark.
- **Ratio de scans non mesuré** (estimation à vue de nez : <30 %). La mesure
  est bon marché — absence de police embarquée / de couche texte. Au-delà de
  ~30 %, « pas d'OCR au MVP » se rouvre.
- **Mapping ISO 14001** : 3 ou 4 exigences à écrire au format authored pour
  valider v0.4 sur pièces. Point ouvert identifié : une NC mineure est
  tolérée *sous plan d'action* — le plan d'action est-il un concept à part
  entière, ou juste une attestation + une sévérité non bloquante ? Ne pas
  trancher avant le mapping.
