# QualiControl — Catalogue d'événements & workflows (DDD) — v0

Trois bounded contexts, trois familles d'événements, trois cycles de vie :

- **Contexte Configuration** : l'authoring des templates de certification et
  le catalogue core de dataTypes. Produit des versions publiées ; ne consomme
  rien du runtime.
- **Contexte Workspace** : l'organisation et son patrimoine — membres, entités
  (SIRET), documents bruts, données d'entité, connecteurs. Vit indépendamment
  de toute certification. C'est le "Mapped/Typed Data Lake" du diagramme.
- **Contexte Certification** : les projets — snapshot de template, scoping,
  éléments de preuve, exigences, analyses, revues. Consomme le patrimoine du workspace
  et les versions publiées de la Configuration, ne possède ni l'un ni l'autre.

La frontière est nette : **le workspace possède les faits (documents, données),
le projet possède les jugements (qualifications, verdicts, statuts).** Un même
document peut être qualifié différemment par deux projets (snapshots
différents) ; le document est un fait workspace, chaque qualification est un
jugement projet.

**L'accès suit la même frontière** : un projet ne voit rien du lake par
défaut. Son périmètre = ses propres ressources (documents/data uploadés dans
le projet) + ce qui lui est explicitement attaché ou accordé depuis le lake.
Toute construction de contexte LLM passe par ce périmètre, via un point de
passage unique (cf. design runtime §5).

---

## 1. Mécanique commune

**Streams.** Chaque événement appartient à exactement un stream d'agrégat :
`workspace:{id}` ou `project:{id}` (les events projet portent aussi le
`workspace_id` pour la tenancy). L'ordre n'est garanti qu'à l'intérieur d'un
stream — c'est suffisant, puisque les handlers relisent l'état.

**Écriture applicative.** Les events sont écrits par l'API ou le worker
(couche applicative, via Drizzle), jamais par des triggers Postgres. Postgres
est un stockage immuable, rien de plus. L'invariant non négociable :
**state + event dans la même transaction** (sinon problème du dual-write :
un crash entre les deux laisse un élément `conform` alors que le document a
changé — la classe de bug qui tue un produit de conformité).

**Événements d'intégration.** Le contexte Certification s'abonne à certains
events Workspace (marqués ⚡ ci-dessous). C'est LE point de fan-out : un
event workspace → le handler énumère les projets concernés → une réaction
par projet, dans le stream du projet. Jamais l'inverse : le Workspace
n'écoute pas les projets.

**Enveloppe** (rappel) : `id, seq, type, schema_version, occurred_at,
workspace_id, project_id?, actor, correlation_id, causation_id, payload,
dispatched_at`.

---

## 2. Contexte Workspace

Agrégats : `Workspace`, `Entity`, `Document`, `DataRecord` (scope entity),
`Connector`.

### Cycle de vie & membres

| Événement | Déclencheur | Notes |
|---|---|---|
| `workspace.created` | Inscription / backoffice | |
| `workspace.updated` | Renommage, réglages | |
| `workspace.archived` | Admin | Soft delete, jamais de purge d'events |
| `workspace.member.invited` | Admin invite (dont consultants) | payload : email, rôle |
| `workspace.member.joined` | Acceptation d'invitation | |
| `workspace.member.role_changed` | Admin | |
| `workspace.member.removed` | Admin | Révoque aussi les permissions projet |

### Entités & données d'entité

| Événement | Déclencheur | Notes |
|---|---|---|
| `entity.created` | Ajout d'un SIRET | |
| `entity.updated` | Modification | |
| `entity.archived` | Admin | |
| `data.record.changed` ⚡ | Formulaire / API / (connecteur) | **Uniquement pour les dataTypes scope=entity.** payload : `{dataTypeKey, recordId, action: created\|updated\|deleted, changedFields}` |

### Documents (patrimoine brut)

| Événement | Déclencheur | Notes |
|---|---|---|
| `document.uploaded` | Upload UI / API | Crée le document + sa version 1 |
| `document.version.created` | Remplacement de fichier | Jamais d'écrasement ; contentHash |
| `document.conversion.completed` ⚡ | Worker (anydoc) | Markdown stocké ; c'est CET event qui rend le document exploitable par les projets |
| `document.conversion.failed` | Worker | Kill switch off, format non géré, erreur → tâche de résolution workspace |
| `document.archived` | Utilisateur | Les projets liés reçoivent l'info via invalidation |

### Connecteurs (post-MVP, mécanique réservée)

| Événement | Déclencheur | Notes |
|---|---|---|
| `connector.connected` / `.disconnected` | Admin | |
| `connector.sync.started` / `.completed` / `.failed` | Cron / webhook | Un sync produit des `data.record.changed` et `document.uploaded` unitaires — le fan-out passe par eux, pas par le résumé de sync |

---

## 3. Contexte Certification

Agrégat racine : `CertificationProject` (contient evidence_items,
requirement_states, review_tasks, data_records scope=project, liens documents).

### Projet

| Événement | Déclencheur | Notes |
|---|---|---|
| `project.created` | Utilisateur choisit template+version | Snapshot figé dans le payload state ; scoping initial |
| `project.scoping.updated` | Formulaire de scoping | Déclenche le workflow P6 (diff d'applicabilité) |
| `project.phase.changed` | Utilisateur / échéances | préparation ⇄ maintien |
| `project.member.granted` / `.revoked` | Admin projet | Permissions par projet (invités) |
| `project.archived` | Utilisateur | |
| `data.record.changed` | Formulaire projet | **dataTypes scope=project** — même type d'event que côté workspace, stream différent ; consommé localement par l'invalidation du projet |

### Périmètre (le data lake vu du projet)

| Événement | Déclencheur | Notes |
|---|---|---|
| `project.document.attached` | Picker depuis le lake, upload direct, suggestion P1 validée, (règle de mapping connecteur) | **L'attache est la porte d'entrée** : qualification et analyse ne voient que les documents attachés |
| `project.document.detached` | Utilisateur | → invalidation des éléments liés |
| `project.data_grant.updated` | Création de projet (besoins du snapshot) / admin | dataTypes scope=entity accessibles au projet ; les scope=project sont accessibles d'office |

### Éléments de preuve (machine à états, cf. design runtime §4.1)

| Événement | Déclencheur | Notes |
|---|---|---|
| `evidence.instantiated` | P1 / P6 | Applicabilité évaluée → instance créée |
| `evidence.deactivated` | P6 | Sortie du périmètre (→ not_applicable), jamais supprimée |
| `evidence.activated` | Scheduler temporel | inactive → expected, alerte |
| `evidence.invalidated` | Résolveur d'invalidation | → stale ; payload : cause (event source) |
| `evidence.expired` | Scheduler temporel | validityDays dépassé |
| `evidence.attested` | **Humain** | Attestation directe `expected → conform \| anomaly`, **sans validateur ni LLM**. payload : décision, auteur, note, sévérité optionnelle (clé de `meta.nonConformitySeverities`). Seul mode de preuve des evidenceTypes `kind: attestation` (entretien, observation, locaux) ; porte de sortie des autres kinds quand le contenu est illisible (scan, conversion échouée). Distinct de `review.completed`, qui statue sur un verdict **existant** : la readiness doit pouvoir compter séparément ce qu'un humain a déclaré et ce que le système a vérifié |
| `evidence.status.changed` | Handlers uniquement | L'event générique de transition ; les autres events d'élément en sont des causes |

### Qualification & liens (jugements sur les faits workspace)

| Événement | Déclencheur | Notes |
|---|---|---|
| `document.qualification.requested` | Réaction à `document.conversion.completed` ⚡ ou lien manuel | Par projet — le même document peut être qualifié N fois |
| `document.qualification.completed` | Worker (LLM + hints du snapshot) | payload : documentTypeKey proposé, confiance |
| `document.qualification.failed` | Worker | → review_task |
| `evidence.document.linked` / `.unlinked` | Auto (confiance haute) ou humain | Alimente le graphe d'invalidation dérivé |

### Analyse & revue

| Événement | Déclencheur | Notes |
|---|---|---|
| `evidence.analysis.requested` | Lien créé / invalidation / réactivation | Job coalescé (60 s) |
| `evidence.analysis.completed` | Worker (pipeline validators) | payload : verdict + provenance complète (model, promptVersion, contentHash, coût) |
| `evidence.analysis.failed` | Worker (après retries) | → review_task |
| `project.llm_budget.exceeded` | Worker (contrôle avant appel LLM) | Analyses mises en attente + alerte backoffice — jamais d'arrêt silencieux ; la levée du plafond ré-enqueue les analyses en attente |
| `review.requested` | humanReview=always, anomalie, confiance basse, échec | |
| `review.completed` | Humain | payload : décision + sévérité optionnelle si le verdict est `anomaly` ; le handler transitionne l'élément. Statue sur un verdict existant — pour un élément jamais analysé, c'est `evidence.attested` |

### Projections (dérivées — émises par le recompute)

| Événement | Déclencheur | Notes |
|---|---|---|
| `requirement.status.changed` | Recompute | Jamais écrit ailleurs |
| `certification.status.changed` | Recompute | Readiness agrégée |

---

## 3bis. Contexte Configuration (authoring des templates)

Agrégats : `TemplateDraft`, `TemplateVersion`, `CoreCatalog` (versionné dans
le code). Stream : `template:{templateKey}`. Ces événements sont
plateforme-niveau (pas de tenancy) — même table `events`, `workspace_id` posé
sur un workspace système "platform".

| Événement | Déclencheur | Notes |
|---|---|---|
| `template.draft.updated` | Édition backoffice (humaine ou assistée par skills IA) | Le draft est au format **authored** (refs core autorisées) ; chaque sauvegarde passe `authoredTemplateSchema` |
| `template.version.published` | Publication explicite | `resolveTemplate()` + `certificationTemplateSchema` exécutés ici ; payload : `{templateKey, version, coreCatalogVersion}` ; la version publiée (format **resolved**) est immuable — c'est elle que les projets snapshotent |
| `template.version.deprecated` | Backoffice | N'affecte pas les projets existants (snapshots auto-suffisants) ; bloque seulement les nouvelles créations |

Le runtime ne s'abonne à rien ici : il lit les versions publiées au moment de
`project.created`, point. La migration assistée d'un projet vers une nouvelle
version (outillage futur) consommera `template.version.published`.

---

### W1 — Constitution du patrimoine (Workspace, continu)

```
upload → document.uploaded → [convert] → conversion.completed ⚡
                                    └──ko──→ conversion.failed → tâche workspace
saisie/API → data.record.changed (scope entity) ⚡
```
Aucune notion de certification ici. Le workspace s'enrichit, point.

### P1 — Création de projet

```
project.created (snapshot + scoping)
  → [instantiate] applicabilité évaluée sur chaque exigence/élément
      → evidence.instantiated × N (statuts initiaux : expected ou inactive selon temporal)
  → project.data_grant.updated (dataTypes scope=entity requis par le snapshot,
      affichés et consentis dans le flow de création)
  → [suggest] candidats du lake proposés à l'attache (métadonnées seulement :
      nom, format, dates — le contenu n'est pas lu)
      → validation humaine → project.document.attached × M → P2
  → [recompute] → requirement.status.changed × N → certification.status.changed
```
Le backfill est une **proposition, pas un accès** : le moteur suggère des
candidats sur métadonnées, l'humain attache — aucun contenu n'entre dans le
périmètre (ni dans un contexte LLM) sans acte explicite. Un workspace riche
donne quand même un projet pré-rempli en trois clics, et l'effet "waouh"
survit à la règle de sécurité.

### P2 — Qualification & liaison (par projet)

```
project.document.attached (picker, upload direct, suggestion P1 validée)
  — document.conversion.completed ⚡ ne déclenche P2 que pour les documents
    déjà attachés à des projets (nouvelle version d'un doc dans le périmètre)
  → qualification.requested → [qualify: LLM + qualificationHints du snapshot]
      → qualification.completed
           ├─ confiance ≥ seuil → evidence.document.linked × k (éléments compatibles)
           └─ confiance < seuil → review.requested ("confirmer le type")
                → review.completed → evidence.document.linked / rejet
```

### P3 — Boucle d'analyse (le cœur)

```
evidence.document.linked | evidence.invalidated | evidence.activated
  → analysis.requested (jobId = analyze:{evidenceItemId}, delay 60 s — coalescence)
  → [analyze] budget ok ? (sinon project.llm_budget.exceeded → attente)
      → cache verdicts ? relecture état frais → pipeline validators
      → analysis.completed
           ├─ conform + humanReview=onAnomaly → evidence.status.changed(conform)
           ├─ conform + humanReview=always   → review.requested
           └─ anomaly                        → review.requested
                → review.completed → evidence.status.changed(conform|anomaly)
  → [recompute] → requirement.status.changed → certification.status.changed
```

### P4 — Invalidation (fan-out inter-contextes)

```
Workspace : data.record.changed (entity) ⚡ | document.version.created ⚡
  → [resolver] énumère les projets dont le PÉRIMÈTRE contient la ressource
      (document attaché / dataType accordé) — hors périmètre : rien, zéro coût
      → par projet : graphe dérivé (bindings + liens) ∪ invalidationRules du snapshot
          → evidence.invalidated × k → P3
Projet : data.record.changed (project) → même résolveur, scope local
```
Un changement de raison sociale = 1 event workspace → N projets × k éléments
invalidées → analyses coalescées + cache. Le coût est borné par construction.

### P5 — Temps (Scheduler quotidien)

```
[housekeeping] balaye les evidence_items
  → fenêtre atteinte   → evidence.activated → P3
  → validité dépassée  → evidence.expired → statut obsolete → expected
  → récurrence due     → nouvelle occurrence attendue
```

### P6 — Changement de scoping

```
project.scoping.updated
  → [re-instantiate] ré-évalue l'applicabilité, diff :
      entrants → evidence.instantiated ; sortants → evidence.deactivated
  → invalidationRules (source=scoping) du snapshot → evidence.invalidated × k → P3
  → [recompute]
```

---

## 5. Règles transverses

1. Un event = un fait passé, nommé au participe (`created`, `completed`),
   jamais un ordre (`create`, `analyze`) — les ordres sont des jobs BullMQ,
   pas des events.
2. Les events ⚡ sont les seuls points de couplage entre contextes, et le
   couplage est unidirectionnel (Workspace → Certification).
3. `evidence.status.changed` est le seul event que le recompute écoute ; tous
   les chemins (analyse, revue, **attestation**, expiration, invalidation)
   convergent vers lui.
4. Les payloads référencent des ids, jamais des objets complets ; l'état en
   base fait foi au moment du traitement.
5. Aucun event ne contient de clé métier de certification en dur — refs du
   snapshot uniquement (généricité, cf. design runtime §9). Vaut aussi pour la
   gradation des écarts : une sévérité transportée dans un payload est une clé
   de `meta.nonConformitySeverities` du snapshot, jamais une valeur connue du
   runtime (« majeure » n'existe nulle part dans le code).
6. Notifications (D-8) : consomme Workspace + Certification, ne produit
   aucun event métier. Un event ne notifie que s'il figure dans
   `notificationPolicies` — le catalogue brut n'est pas un bus de notifs.
   Contextes futurs : Billing (workspace), Connecteurs comme contexte à
   part entière si leur logique grossit.
