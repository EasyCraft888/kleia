# QualiControl — Backlog (epics & issues) — brouillon pour revue

Dérivé de `CLAUDE.md` + `.context/` (01, 02, 10, 20, 30, 31, 32, 40, 50).
Statut : **brouillon local**, à valider avant insertion ClickUp.

Règle de découpage : **tranche verticale**. Chaque issue de T1→T6 traverse
contrôleur → use case → ports → infra → worker → events → DB et se termine par
un test. Chaque comportement de la tranche se TDD (D-10) : rouge → vert →
refactor, un à la fois ; la DoD de tranche reste l'E2E. Les seules issues
horizontales assumées sont T0 (scaffold) et une partie de FR (fronts) / OPS.

Convention d'ID : `D-*` décisions, `T0..T6-*` tranches, `EV-*` évals,
`FR-*` fronts, `QP-*` template Qualiopi, `OPS-*` exploitation.
« bloque » = dépendance ClickUp *blocking* ; « bloqué par » = *waiting on*.

---

## Vue d'ensemble

| Epic | Titre | Issues | Nature |
|---|---|---|---|
| **E0** | Décisions bloquantes & dé-risquage | 10 | non-code, parallélisable |
| **E1** | T0 — Scaffold & garde-fous outillés | 5 | horizontal assumé |
| **E2** | T1 — Upload → conversion → outbox → dispatcher | 6 | vertical |
| **E3** | T2 — Template → projet → recompute → attestation | 7 | vertical |
| **E4** | T3 — Périmètre → qualification → liens | 6 | vertical |
| **E5** | T4 — Analyse → verdict ancré → revue | 6 | vertical |
| **E6** | T5 — Données typées → invalidation → cache | 6 | vertical |
| **E7** | T6 — Temporel → budget | 4 | vertical |
| **E8** | Prompts & évals (gate CI) | 4 | transverse |
| **E9** | Fronts (web + backoffice) | 8 | suit les tranches |
| **E10** | Template Qualiopi (produit) | 3 | data, hors runtime |
| **E11** | Exploitation, RGPD, sécurité | 4 | transverse |

**Chemin critique** : D-1 → T0 → T1 → T2 → T3 → T4 → T5 → T6.
**Chemin critique parallèle (risque produit)** : D-4 (accord OF) → D-5
(provider DPA) → EV-1 → EV-3 (baseline `anomalyRecall`). Si cette branche
échoue, T4 change de promesse produit — la faire avancer **avant** d'écrire T4.

---

# E0 — Décisions bloquantes & dé-risquage

Aucune ligne de code. Trois de ces tickets bloquent des tranches entières ;
les autres bornent un risque déjà écrit dans `01-decisions.md` §En suspens.

### D-1 — Trancher le vocabulaire `Proof` ✅ **FAIT (2026-08-24)**
Tranché : trois niveaux, trois mots. `RequirementGroup` (ex-critère) →
`Requirement` (ex-indicateur, l'exigence du référentiel) → `EvidenceType` /
`EvidenceItem` (ce qu'il faut fournir, porte la machine à états) → la preuve
proprement dite = la matière (`DocumentVersion`, `DataRecord`, attestation).
Justification complète et options écartées : `01-decisions.md` §Vocabulaire du
domaine.
- **Livrable** : décision actée + renommage propagé dans `.context`
  (20, 22, 30, 31, 32, 40, 50), `CLAUDE.md` et ce backlog, même commit.
  Non-régression vérifiée : typecheck strict 0 erreur, aller-retour
  authored → resolve → snapshot vert sur l'extrait Qualiopi, test négatif vert,
  48 events toujours au catalogue.
- **Débloque** : T0-4, T1-1 (première migration), toute écriture d'event.
- Taille : S · *hors code, mais premier sur le chemin critique*

### D-2 — Mapping ISO 14001 : 3–4 exigences au format authored
Valide le schéma v0.4 sur pièces (hypothèse explicite de `02-cadrage`). Point
ouvert connu : **une NC mineure tolérée sous plan d'action** — le plan d'action
est-il un concept de première classe, ou une attestation + une sévérité non
bloquante ? Ne pas trancher avant le mapping.
- **Livrable** : JSON authored dans `.context/` + verdict écrit sur le plan
  d'action + éventuel v0.5 du schéma.
- **Bloque** : T2-1 (le schéma part en package).
- Taille : M

### D-3 — Mesurer le ratio de scans dans les documents existants
Estimation à vue de nez <30 %, **non mesurée**. La mesure est bon marché
(absence de couche texte / de police embarquée). Au-delà de ~30 %, « pas d'OCR
au MVP » se rouvre.
- **Livrable** : script de mesure jetable + chiffre + décision OCR confirmée ou
  rouverte dans `01-decisions.md`.
- **Bloque** : rien mécaniquement — **informe** T1-4 (échecs de conversion) et
  le dimensionnement de la file de revue.
- Taille : S

### D-4 — Accord écrit des OF pour l'usage de leurs documents comme corpus
Non obtenu. **Bloque la constitution légale du corpus, donc tout benchmark.**
- **Livrable** : accord signé (au moins 1 OF) + modèle réutilisable + registre
  « OF source » par cas pour le droit à l'effacement.
- **Bloque** : EV-1, EV-2, EV-3, EV-4.
- Taille : M · *non technique, délai externe → à lancer aujourd'hui*

### D-5 — Choisir le provider LLM EU sous DPA
Contrainte dure : EU + DPA (open source *ou* propriétaire). DeepSeek API
officielle écartée. Le choix du *modèle* se fait par éval (EV-4) ; ce ticket
ne fait que **rendre les endpoints utilisables légalement**.
- **Livrable** : DPA signé chez ≥1 provider (OVH / Scaleway / Mistral),
  credentials en env, coût au token documenté.
- **Bloque** : T3-4 (adapter `LlmClient`), EV-4.
- Taille : M

### D-6 — Trancher l'UX de l'inbox de revue ✅ **FAIT (2026-08-24)**
Deux files liées, alignées Workspace (faits) / Certification (jugements).
Détail : `01-decisions.md` §Inbox, identité, notifications.
- **Bloque** : FR-6.
- Taille : S

### D-7 — Choisir la solution d'authentification / gestion d'identité ✅ **FAIT (2026-08-24)**
`better-auth`, magic link + Google + Microsoft. Autorisation dans le domaine.
Détail : `01-decisions.md` §Inbox, identité, notifications.
- **Bloque** : FR-2, OPS-4. T1 reste stubbé.
- Taille : S

### D-8 — Trancher la mécanique d'alerte (budget dépassé, DLQ, conversion KO) ✅ **FAIT (2026-08-24)**
Contexte Notifications in scope : SSE + e-mail, préférences par type × canal,
registre `notificationPolicies`. Détail : `01-decisions.md`.
- **Bloque** : T6-2, FR-8.
- Taille : S

### D-9 — Web **et** backoffice bilingues dès le départ ✅ **FAIT (2026-08-24)**
Chrome FR (défaut) + EN sur `apps/web` **et** `apps/backoffice` ; contenu
métier (snapshot, LLM, refs, JSON authored) non traduit. Une `locale` par
user. Détail : `01-decisions.md` §i18n chrome.
- **Bloque** : T0-1, T0-2, FR-2 (switch web), FR-7 (switch backoffice).
- Taille : S

### D-10 — TDD de la tranche ✅ **FAIT (2026-08-24)**
Rouge → vert → refactor, un comportement à la fois, jamais une couche.
Outside-in borné. DoD inchangée (E2E vert). Détail : `01-decisions.md`
§Stratégie.
- **Bloque** : rien mécaniquement — **informe** toutes les tranches / FR /
  pickup-task.
- Taille : S

---

# E1 — T0 : scaffold & garde-fous outillés

Seule étape non verticale, volontairement squelettique. Aucune table métier,
aucun CRUD : uniquement de quoi rendre les invariants **vérifiables**.

### T0-1 — Monorepo pnpm + tsconfig strict
`pnpm-workspace.yaml`, `tsconfig.base.json`, les 4 apps et 7 packages de
`10-monorepo-structure.md` §1 créés **vides** (un `index.ts` chacun), scripts
racine (`dev`, `test`, `lint`, `typecheck`). `apps/web` et `apps/backoffice`
naissent **feature-based** : `src/app/`, `src/shared/`, `src/features/` vides
— pas un `src/components/` à remplir plus tard.
i18n chrome (D-9), **les deux apps** : kit `shared/i18n` +
`app/locales/{fr,en}.ts` (`app.title`) + provider dans le shell ; `en
satisfies typeof fr` ; smoke `t('app.title')` dans chacune. Pas de switcher,
pas de persist serveur, pas de `packages/i18n`.
- **DoD** : `pnpm install && pnpm typecheck` verts ; une clé absente de `en`
  dans **web ou backoffice** casse le typecheck.
- **Bloqué par** : D-9
- Taille : S

### T0-2 — Règle des dépendances lintée (eslint-plugin-boundaries)
La règle du §2 outillée **dès le jour 1** : `domain` ne dépend que de
`template-schema` + zod ; `ports` jamais d'une lib d'infra ; seul `infra`
importe drizzle-orm / bullmq / ai / @aws-sdk / @firecrawl/anydoc.
Sur `apps/web` **et** `apps/backoffice` (`app/`, `features/`) :
`react/jsx-no-literals` (allowlist ponctuation / chiffres) — une string
chrome en dur échoue `pnpm lint` (D-9).
- **DoD** : un import interdit ajouté volontairement fait échouer `pnpm lint` ;
  un `<button>Connexion</button>` dans `apps/web` **ou** `apps/backoffice`
  aussi.
- **Bloqué par** : T0-1
- Taille : M · *le garde-fou le plus rentable du repo*

### T0-3 — Environnement local : compose Postgres + Redis, config typée
`docker compose` (pg + redis), chargement `.env` validé par zod au boot
(fail-fast), `pnpm dev` qui lance api + worker.
- **DoD** : `pnpm dev` démarre les deux apps sur une base vierge ; une variable
  manquante fait échouer le boot avec un message exploitable.
- **Bloqué par** : T0-1
- Taille : M

### T0-4 — Drizzle + `pnpm db:migrate` (outillage, zéro table métier)
drizzle-kit configuré, dossier de migrations, connexion Neon/pg locale.
Les tables arrivent **avec les tranches qui en ont besoin**, pas ici.
- **DoD** : une migration bidon s'applique et se rejoue proprement.
- **Bloqué par** : T0-3, D-1
- Taille : S

### T0-5 — CI GitHub Actions
install (cache pnpm) → lint (dont boundaries) → typecheck → test unitaire →
test:e2e (services pg + redis). Gate évals branché plus tard (EV-3).
- **DoD** : la CI est rouge sur une PR qui viole la règle de frontières.
- **Bloqué par** : T0-2
- Taille : M

---

# E2 — T1 : upload → conversion → outbox → dispatcher

**Preuve E2E de la tranche** : upload d'un PDF ⇒ markdown en base + chaîne
`document.uploaded → document.conversion.completed` corrélée par
`correlation_id`.

### T1-1 — Invariant n°1 : `UnitOfWork` + table `events` (log + outbox)
Table `events` (§3.1 : `seq`, `correlation_id`, `causation_id`, `dispatched_at`,
index partiel sur `dispatched_at IS NULL`), port `UnitOfWork` avec
`tx.events.append`, adapter Drizzle, `InMemoryUnitOfWork` + `FakeClock` dans
`ports/testing`.
- **DoD** : un test prouve qu'une exception après `append` **ne laisse ni
  l'état ni l'event** ; un test prouve qu'on ne peut pas écrire d'état sans
  event dans le même `run()`.
- **Bloqué par** : T0-4, D-1
- Taille : M · *tout le système repose là-dessus*

### T1-2 — Upload de document (HTTP → R2 → state + event)
`POST /workspaces/:id/documents` : DTO zod (`contracts`), stockage R2 via port
`ObjectStorage` (URL présignée), tables `workspaces`, `documents`,
`document_versions` (contentHash), event `document.uploaded` **dans la même
transaction**. Acteur stubbé (cf. D-7).
- **DoD** : E2E HTTP → DB ; l'objet est en R2, l'event présent avec
  `dispatched_at IS NULL`.
- **Bloqué par** : T1-1
- Taille : L

### T1-3 — Dispatcher : outbox → BullMQ
Boucle `FOR UPDATE SKIP LOCKED` (polling 500 ms), carte de souscriptions
**déclarative** (`subscriptions.ts`, pas de scan de décorateurs), ports
`EventStore` + `JobQueue`, adapter BullMQ, `jobId = '<handler>:<eventId>'`,
4 queues (`convert`, `analyze`, `recompute`, `housekeeping`) avec leur config
de concurrency.
- **DoD** : un event redispatché après crash simulé (entre enqueue et
  `dispatched_at`) **ne produit pas** un second job.
- **Bloqué par** : T1-1
- Taille : L

### T1-4 — Handler de conversion anydoc → markdown
Port `DocumentConverter`, adapter `@firecrawl/anydoc` (**version épinglée**),
kill switch `DOCUMENT_CONVERTER=anydoc|none` (off = blocage explicite, jamais
de dégradé silencieux), markdown en JSONB + contentHash, events
`document.conversion.completed` / `.failed`.
- **DoD** : PDF natif ⇒ markdown en base ; `DOCUMENT_CONVERTER=none` ⇒
  `conversion.failed` + `review_task` workspace, pas d'exception muette.
- **Bloqué par** : T1-3
- Taille : L

### T1-5 — Fiabilité des handlers : retries, DLQ, `*.failed`
Backoff exponentiel (5 tentatives, 30 s → 15 min), DLQ, event `*.failed` +
`review_task` + visibilité, distinction erreurs retryables / erreurs de contenu
(§8 du design runtime).
- **DoD** : un converter qui échoue 5 fois produit exactement un
  `conversion.failed` et une tâche de revue, pas dix.
- **Bloqué par** : T1-4
- Taille : M

### T1-6 — Audit trail par `correlation_id` (DoD de la tranche)
Log structuré portant `correlation_id`/`causation_id`, lecture d'une chaîne
(`EventStore.listByCorrelation`), E2E complet de T1.
- **DoD** : le test affiche la chaîne corrélée `document.uploaded →
  document.conversion.completed` ; **c'est la Definition of Done de T1**.
- **Bloqué par** : T1-4
- Taille : M

---

# E3 — T2 : template → projet → recompute → attestation

**Preuve E2E (DoD étendue de `02-cadrage`)** : créer un projet depuis un
**template fictif non-Qualiopi** ⇒ checklist instanciée + readiness ventilée,
avec un élément `kind: attestation` satisfait **sans aucun appel LLM** et une
anomalie **gradée**, sans qu'aucune clé de référentiel n'existe dans le runtime.

### T2-1 — `packages/template-schema` (éclatement de la spec exécutable)
Sortir `20-template-schema.ts` (v0.4) + `21-core-datatypes.catalog.ts` du
dossier `.context` vers un vrai package : schémas authored/resolved,
`Condition`, `SufficiencyExpr`, `resolveTemplate()`, catalogue core versionné.
Tests aller-retour + négatifs (refs cassées détectées).
- **DoD** : `22-qualiopi.template.excerpt.json` passe authored → resolve →
  snapshot ; une ref `core.*` inconnue échoue avec un message utilisable.
- **Bloqué par** : T0-1, D-2
- Taille : L

### T2-2 — Publication d'une version de template
Contexte Configuration : draft authored validé à chaque sauvegarde
(`template.draft.updated`), publication = `resolveTemplate()` +
`certificationTemplateSchema` (`template.version.published`), version publiée
**immuable**, `template.version.deprecated` bloque les nouvelles créations sans
toucher aux projets existants.
- **DoD** : republier la même version échoue ; déprécier n'altère aucun projet.
- **Bloqué par** : T2-1, T1-1
- Taille : M

### T2-3 — Création de projet : snapshot + scoping + instanciation
`project.created` (snapshot JSONB figé : templateKey + version + contenu
résolu), entité riche `CertificationProject`, évaluation d'applicabilité →
`evidence_items` (`evidence.instantiated` × N, statut initial `expected` ou
`inactive` selon `temporalRules` résolues en dates), `project.data_grant.updated`
pour les dataTypes `scope=entity` requis (auto-affichés révocables).
- **DoD** : E2E création ⇒ N instances conformes à l'applicabilité du template
  fictif (dont un cas d'applicabilité **imbriquée**).
- **Bloqué par** : T2-2
- Taille : L

### T2-4 — Recompute : projections dérivées + readiness ventilée
`SufficiencyEvaluator` (ET/OU + overrides conditionnels), handler `recompute`
déterministe/idempotent/gratuit, `requirement_states` + statut de certification,
readiness = `{satisfied, atRisk, pending, notApplicable, attested,
byAnomalySeverity, computedAt}`, events `requirement.status.changed` /
`certification.status.changed`.
- **DoD** : rejouer le recompute 100× ne change ni l'état ni le nombre d'events ;
  aucun statut d'exigence n'est écrit par une autre voie (test).
- **Bloqué par** : T2-3
- Taille : L

### T2-5 — `EvidenceItem` : machine à états + attestation humaine
Entité `EvidenceItem` avec `transition(to, cause)` **seul chemin** de changement de
statut (toute transition illégale throw), event `evidence.attested` →
`expected → conform | anomaly` sans validateur ni LLM, sévérité optionnelle
prise dans `meta.nonConformitySeverities` du **snapshot**, marque d'attestation
(auteur, date) portée par l'élément.
- **DoD** : l'API n'écrit jamais un statut (test) ; un élément attesté compte
  dans `readiness.attested` et **jamais** dans les vérifiées ; une sévérité
  inconnue du snapshot est rejetée.
- **Bloqué par** : T2-4
- Taille : L · *garde-fou « attestée ≠ vérifiée » non négociable*

### T2-6 — Template fictif de test + garde mécanique de généricité
Template non-Qualiopi exhibant les cas tordus : applicabilité imbriquée,
override de suffisance, élément partagé entre deux exigences,
`kind: attestation`, échelle de sévérités graduée.
- **DoD** : test/lint qui **échoue** si une clé de certification (`qualiopi`,
  `ind-01`, un nom d'élément de preuve) apparaît dans le code runtime — l'invariant n°2
  devient vérifié, plus seulement respecté.
- **Bloqué par** : T2-1
- Taille : M

### T2-7 — E2E T2 complet (DoD de la tranche)
Chaîne corrélée : `template.published → project.created → evidence.instantiated*
→ evidence.attested → evidence.status.changed → requirement.status.changed →
certification.status.changed`.
- **DoD** : E2E vert HTTP → worker → DB, zéro appel LLM sur tout le parcours.
- **Bloqué par** : T2-5, T2-6
- Taille : M

---

# E4 — T3 : périmètre → qualification → liens

**Preuve E2E** : attacher un document ⇒ lien proposé ou créé selon la confiance.

### T3-1 — Périmètre documentaire : attache / détache
`project_document_attachments`, events `project.document.attached` /
`.detached`. **L'attache est la porte d'entrée** : rien du lake n'est
atteignable sans elle.
- **DoD** : un document non attaché est invisible du projet — prouvé par un
  test, pas par une convention.
- **Bloqué par** : T2-3
- Taille : M

### T3-2 — Backfill à la création : proposition sur métadonnées
Suggestion de candidats du lake **sur métadonnées seulement** (nom, format,
dates) — aucun contenu lu avant attache humaine.
- **DoD** : un test prouve qu'aucun markdown n'est lu pendant la suggestion.
- **Bloqué par** : T3-1
- Taille : M

### T3-3 — `assembleEvidenceContext` : point de passage unique
La **seule** fonction qui construit un contexte LLM : versions de documents
liées (épinglées) + `data_records` des dataTypes accordés + scoping + snapshot.
Rien d'autre n'est atteignable par construction.
- **DoD** : test qui échoue si un second chemin de code lit le lake (règle de
  lint ou test d'architecture) ; hashes de provenance produits ici.
- **Bloqué par** : T3-1
- Taille : L · *invariant n°4*

### T3-4 — Port `LlmClient` + adapter Vercel AI SDK (EU/DPA) + anonymisation
`generateObject`, temperature 0, pas d'outils, pas de streaming. Anonymisation
regex (emails, tél, IBAN, NIR, dates de naissance) **avant** envoi. Les noms
propres ne sont pas couverts ⇒ les evidenceTypes nominatifs restent
`humanReview: always`, et l'UI ne prétend pas le contraire.
- **DoD** : un endpoint hors liste DPA fait échouer le boot ; test de la regex
  sur un jeu de chaînes ; aucune table de correspondance persistée.
- **Bloqué par** : T3-3, D-5
- Taille : L

### T3-5 — Qualification LLM d'un document attaché
`document.qualification.requested/completed/failed`, prompt nourri par les
`qualificationHints` du snapshot, sortie = documentTypeKey + confiance,
confiance ≥ seuil ⇒ `evidence.document.linked` × k, sinon `review.requested`
(« confirmer le type »).
- **DoD** : E2E des deux branches (haute et basse confiance) sur le template
  fictif.
- **Bloqué par** : T3-4
- Taille : L

### T3-6 — Revue humaine de qualification (API)
`review_tasks` : lister, statuer, `review.completed` → le **handler**
transitionne (l'API n'écrit rien), création/rejet de liens.
- **DoD** : E2E confiance basse → revue → `evidence.document.linked`.
- **Bloqué par** : T3-5
- Taille : M

---

# E5 — T4 : analyse → verdict ancré → revue

**Preuve E2E** : un élément passe `conform` de bout en bout, verdict ancré et
auditable. ⚠️ Ne pas démarrer sans qu'EV-3 ait au moins un chiffre : c'est ici
que le pari LLM se solde.

### T4-1 — Registry de validateurs (pas d'eval dynamique)
Contrat `EvidenceValidator` dans `domain`, registry versionné référencé par clé,
**config validée au boot** contre le schéma du validateur.
- **DoD** : une clé de validateur inconnue ou une config invalide fait échouer
  le boot ; aucune évaluation dynamique nulle part (test).
- **Bloqué par** : T2-1
- Taille : M · *invariant n°7*

### T4-2 — `packages/prompts` : fichiers versionnés + `prompts.lock.json`
Prompts = fichiers du repo avec frontmatter `version`, lockfile de hashes,
test CI qui **casse le build** si un corps change sans bump (le cache de
verdicts serait corrompu).
- **DoD** : modifier un prompt sans bumper rend la CI rouge.
- **Bloqué par** : T0-5
- Taille : M · *invariant n°6*

### T4-3 — Validateur `llm.evidence-analysis` + ancrage mécanique des citations
Sortie zod (`conform | anomaly` seulement — `error` est système), findings et
checklist **ancrés par citations exactes** ; citation absente du markdown ⇒
confiance forcée à 0 ⇒ revue obligatoire. Anti-injection : document = donnée,
zéro outil côté LLM, heuristique de motifs.
- **DoD** : un document contenant une instruction injectée ne change pas le
  verdict ; une citation inventée déclenche la revue automatiquement.
- **Bloqué par** : T4-1, T4-2, T3-3
- Taille : L

### T4-4 — Pipeline d'analyse : coalescence + provenance
`evidence.analysis.requested` (jobId `analyze:{evidenceItemId}`, delay 60 s),
handler qui **relit l'état frais** (jamais le payload), verrou applicatif
`FOR UPDATE` sur l'élément, `evidence.analysis.completed/failed` avec provenance
complète (`validatorKey, promptKey, promptVersion, model, contentHash,
dataHash, costTokens`).
- **DoD** : 5 déclenchements en 60 s ⇒ 1 seule analyse, sur l'état final.
- **Bloqué par** : T4-3
- Taille : L

### T4-5 — Politique de revue humaine `always | onAnomaly`
`conform` + `onAnomaly` ⇒ transition directe ; `conform` + `always` ⇒
`review.requested` ; `anomaly` ⇒ toujours revue. `review.completed` porte une
sévérité optionnelle, le handler transitionne.
- **DoD** : un verdict négatif n'est **jamais** final sans humain (test des
  trois branches) ; `never` n'existe pas dans le code.
- **Bloqué par** : T4-4
- Taille : M · *invariant n°5*

### T4-6 — E2E T4 + balayage des analyses fantômes
Chaîne complète lien → analyse → verdict → revue → recompute ; balayage
horaire qui repasse en `stale` toute analyse sans issue au-delà d'un TTL.
- **DoD** : E2E vert ; aucun élément ne peut rester en `analyzing` fantôme.
- **Bloqué par** : T4-5
- Taille : M

---

# E6 — T5 : données typées → invalidation → cache

**Preuve E2E** : modifier la raison sociale ⇒ éléments `stale` ⇒ ré-analyses
coalescées, cache prouvé.

### T5-1 — Données typées : saisie → `data_records` → `data.record.changed`
**Manquant dans le découpage T1–T6 d'origine** : l'invalidation par la donnée
n'a rien à invalider tant que les `data_records` n'existent pas. Formulaire
généré depuis les `fields` du dataType (scope `entity` et `project`), payload
JSONB validé zod à l'écriture, event `data.record.changed` avec `changedFields`.
- **DoD** : un champ hors schéma est rejeté ; l'event porte le delta, pas
  l'objet.
- **Bloqué par** : T2-3
- Taille : L

### T5-2 — Résolveur d'invalidation (graphe dérivé)
Handler unique abonné à `document.version.created`, `data.record.changed`,
`project.scoping.updated`. Cas nominal **dérivé, zéro déclaration** : liens
`evidence_document_links` + `dataBindings` des evidenceTypes. → `evidence.invalidated`
→ `stale` → `evidence.analysis.requested`.
- **DoD** : remplacer un document invalide exactement les éléments liés, ni
  plus ni moins.
- **Bloqué par** : T5-1, T4-4
- Taille : L

### T5-3 — Fan-out inter-contextes (P4)
Un event Workspace ⚡ → énumération des projets dont le **périmètre** contient
la ressource → réaction par projet dans son propre stream. Hors périmètre :
rien, coût zéro. `invalidationRules` explicites du snapshot pour les cas
transverses (raison sociale → `all`).
- **DoD** : un projet qui n'a pas attaché le document ne reçoit aucun job.
- **Bloqué par** : T5-2
- Taille : M

### T5-4 — Cache de verdicts
Clé `(contentHash, dataHash, validatorKey, configHash, promptVersion, model)`,
table `verdict_cache`. Une invalidation large qui retombe sur des contenus
inchangés rejoue le cache au lieu d'appeler le LLM.
- **DoD** : E2E qui compte les appels LLM — invalidation `all` sur contenus
  inchangés ⇒ **zéro** appel ; changement de `model` ⇒ cache intégralement
  contourné.
- **Bloqué par** : T5-2
- Taille : L · *invariant n°10*

### T5-5 — P6 : changement de scoping (diff d'applicabilité)
`project.scoping.updated` → ré-évaluation → diff : entrants
`evidence.instantiated`, sortants `evidence.deactivated` (`not_applicable`, **jamais
supprimées** — l'historique est une feature) → `invalidationRules`
source=scoping → recompute.
- **DoD** : un aller-retour de scoping ne perd aucun élément ni aucun verdict.
- **Bloqué par** : T5-2
- Taille : L

### T5-6 — E2E T5 (DoD de la tranche)
- **DoD** : changement de raison sociale ⇒ N projets × k éléments `stale` ⇒
  analyses coalescées ⇒ hits de cache mesurés dans le log.
- **Bloqué par** : T5-3, T5-4
- Taille : M

---

# E7 — T6 : temporel → budget

### T6-1 — Scheduler quotidien (fenêtres, expirations, récurrences)
Repeatable job `housekeeping` : fenêtre atteinte → `evidence.activated`
(inactive → expected), `validityDays` dépassé → `evidence.expired` (→ obsolete →
expected), récurrence due (`annual`, `perDelivery`) → nouvelle occurrence.
Le scheduler **n'écrit rien directement** : il émet des events.
- **DoD** : horloge injectée, test qui avance le temps de 400 jours et vérifie
  les transitions ; `perDelivery` déclenchable manuellement tant que les
  données de prestations n'existent pas.
- **Bloqué par** : T2-5
- Taille : L

### T6-2 — Budget LLM par projet : attente explicite
Port `LlmBudget` (`tryConsume` avant l'appel, `record` après), seuil
configurable, dépassement → `project.llm_budget.exceeded` → analyses **mises
en attente** + alerte ; la levée du plafond **ré-enqueue** les analyses en
attente.
- **DoD** : jamais d'arrêt silencieux ni de troncature silencieuse (test) ;
  le ré-enqueue à la levée est prouvé par E2E.
- **Bloqué par** : T4-4, D-8
- Taille : L

### T6-3 — Comptabilité des coûts (`llm_usage`)
Enregistrement tokens in/out + coût par appel, agrégation par projet et par
workspace, exposition backoffice.
- **Bloqué par** : T6-2
- Taille : M

### T6-4 — E2E T6 (DoD de la tranche)
- **DoD** : fenêtre atteinte ⇒ `evidence.activated` ; plafond atteint ⇒ attente
  explicite puis reprise.
- **Bloqué par** : T6-1, T6-2
- Taille : S

---

# E8 — Prompts & évals (gate CI)

⚠️ **Le risque produit n°1 du projet vit ici.** Aucune baseline
`anomalyRecall` n'est chiffrée et aucun plan B n'est écrit : si aucun modèle
sous DPA ne tient la barre, le produit se découvre **à T4** comme une aide à la
préparation et non un juge. Faire avancer cette branche **en parallèle** des
tranches, pas après.

### EV-1 — Harness `pnpm eval` paramétré par modèle
`pnpm eval --prompt <key> --model <id>`, corpus téléchargé depuis le **bucket
R2 privé** par la CI (credentials), jamais en clair dans git. Le repo ne
contient que le harness.
- **Bloqué par** : D-4, D-5
- Taille : L

### EV-2 — Format de cas annoté : verdict attendu **+ citation exacte**
La citation est prise sur la version **pseudonymisée**. Sans elle, l'ancrage
n'est pas testable et un modèle qui a raison par hasard passe le gate. Tag
« OF source » par cas pour le droit à l'effacement.
- **Bloqué par** : EV-1
- Taille : M

### EV-3 — Métrique `anomalyRecall` + baseline chiffrée + gate CI
3 runs à T=0, vote majoritaire, merge bloqué sous la baseline. **Livrable
inclus : le repositionnement produit écrit d'avance**, au cas où aucun modèle
ne tienne la barre.
- **Bloqué par** : EV-2
- **Bloque** : ouverture réelle de T4-3 (à défaut : T4 se fait, mais en sachant
  qu'on ne sait pas)
- Taille : L

### EV-4 — Benchmark multi-modèles sous DPA → modèle par défaut
Comparaison à format identique. Rappel : changer de modèle en production
réinvalide **intégralement** le cache de verdicts (donc re-facture).
- **Bloqué par** : EV-3
- Taille : M

---

# E9 — Fronts (web + backoffice)

Chaque écran suit la tranche qui lui donne sa donnée — pas de front construit
en avance. **Organisation feature-based** (`apps/web` et `apps/backoffice`) :
une feature = UI + hooks + API + routes de *cette* capacité. Interdit : un
axe `components/` / `hooks/` / `pages/` en racine. Détail :
`.context/10-monorepo-structure.md` §7.
**i18n (D-9)** : FR-2…FR-8 ajoutent `locales/{fr,en}.ts` dans leur feature et
un import dans `app/i18n.ts` ; aucune string chrome en dur (web **et**
backoffice). FR-7 pose le switch FR | EN du shell backoffice (même champ
`locale` que FR-2).

### FR-1 — Client API typé depuis `contracts` — *bloqué par T1-2* — S
### FR-2 — Authentification + invitation de membres (dont consultants)
Pose le switch FR | EN dans le chrome connecté ; persiste `locale` sur le
user `better-auth` (write-through si `localStorage` a déjà une valeur).
Pas de sélecteur sur le login. — *bloqué par D-7, D-9, T1-2* — L
### FR-3 — Lake documentaire : upload, liste, statut de conversion — *bloqué par T1-6, FR-1* — M
### FR-4 — Création de projet : formulaire de scoping réactif
Utilise `ConditionEvaluator` **importé du même package que le serveur**
(cohérence garantie, §7 de la structure). — *bloqué par T2-3* — L
### FR-5 — Checklist d'éléments de preuve + readiness **ventilée**
Jamais réduite à un pourcentage : « 24 satisfaits, dont 5 sur attestation
manuelle non vérifiée » + ventilation par sévérité. Bouton d'attestation
humaine. — *bloqué par T2-5* — L
### FR-6 — Inbox de revue (qualification, verdicts, conversions KO) — *bloqué par D-6, T3-6, T4-5* — L
### FR-7 — Backoffice : authoring de templates assisté par skills IA
Édition produisant des **patchs JSON** ; le schéma zod est la barrière, peu
importe qui édite. Prévisualisation via `template-schema`. Pose le switch
FR | EN du chrome backoffice (même `locale` user que FR-2). — *bloqué par
T2-2, D-9* — L
### FR-8 — Backoffice : exploitation (coûts, budget, DLQ, tâches en échec) — *bloqué par T6-3, D-8* — M

---

# E10 — Template Qualiopi (produit, pas runtime)

### QP-1 — Valider les textes officiels des exigences avec Romain
Tous les `[À VÉRIFIER]` de `22-qualiopi.template.excerpt.json` levés, mot à
mot, contre le guide de lecture. — *bloque QP-2* — M
### QP-2 — Template Qualiopi complet au format authored + tests de template
Les 32 exigences, ses propres tests — **mais il n'est jamais le juge de
l'architecture** (les E2E restent sur le template fictif). — *bloqué par QP-1,
T2-1* — L
### QP-3 — Prompts Qualiopi par evidenceType + cas d'éval associés — *bloqué par QP-2, EV-2* — L

---

# E11 — Exploitation, RGPD, sécurité

### OPS-1 — Déploiement : VPS Hostinger (api + worker), Neon, R2, Redis
Api et worker se déploient séparément, partagent les packages. — *bloqué par
T1-6* — L
### OPS-2 — Observabilité : logs structurés `correlation_id`, métriques par
queue, profondeur de DLQ, alerting. — *bloqué par OPS-1, D-8* — M
### OPS-3 — Conformité RGPD opérationnelle
Registre de traitement, DPA archivés, politique de rétention, droit à
l'effacement (par OF source, corpus inclus), pas de table de correspondance
d'anonymisation persistée. — *bloqué par D-4, D-5* — M
### OPS-4 — Durcissement de la tenancy
`workspace_id` partout + garde applicative dans **chaque** repository, et un
test qui prouve qu'aucune requête cross-workspace ne passe hors backoffice.
RLS = plus tard, défense en profondeur. — *bloqué par T2-3, D-7* — M

---

## Ce que ce plan a délibérément écarté

Aligné sur `CLAUDE.md` §Hors scope : génération de documents, offre NDA, page
RNQ, OCR/scans, extraction structurée par documentType, scoring pondéré et
seuils statistiques, nœud de comptage `atLeast`, connecteurs, RLS, feature
flags, CQRS / event sourcing / microservices, seconde certification
commerciale. Aucun ticket ne les prépare — pas même « pour plus tard ».

## Trous relevés dans `.context` pendant le découpage

1. **Authentification** : tranché D-7 (`better-auth`).
2. **Alerting / Notifications** : tranché D-8 (registre `notificationPolicies`).
3. **Saisie des données typées** : les `data_records` sont supposés exister dès
   T5 (invalidation par la donnée) mais aucune tranche ne les crée (→ T5-1).
