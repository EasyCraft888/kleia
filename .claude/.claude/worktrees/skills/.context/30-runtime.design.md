# QualiControl — Moteur de monitoring (runtime event-driven) — v0

Le système est coupé en deux moteurs. Le **moteur de configuration** (template snapshotté, cf. `certification-template.schema.ts`) définit *quoi* vérifier. Le **moteur de monitoring**, décrit ici, définit *comment* le système observe, analyse et re-valide — et il ne contient **aucune connaissance d'une certification particulière**. La règle de généricité est absolue : si une clé `qualiopi`, `ind-01` ou un nom d'élément de preuve apparaît dans le code du runtime, c'est un bug de design. Le runtime ne lit que le snapshot du projet.

---

## 1. Vue d'ensemble du flux

```
Upload / Connecteur / Formulaire / Cron
        │
        ▼
┌──────────────────┐    write state + event      ┌─────────────────┐
│  API (NestJS)    │──── (même transaction) ────▶│  Postgres        │
└──────────────────┘                             │  · state tables  │
                                                 │  · events (log + │
        ┌────────────────────────────────────────│    outbox)       │
        │  dispatcher (SKIP LOCKED)              └─────────────────┘
        ▼
┌──────────────────┐     jobs (jobId = handler:eventId)
│  Redis / BullMQ  │◀──────────────────────────────────┐
└──────────────────┘                                   │
        │                                              │
        ▼                                              │
┌──────────────────┐   handlers: conversion,           │
│  Worker (NestJS) │   qualification, analyse LLM,     │
│                  │   invalidation, recompute,        │
│                  │   fenêtres temporelles            │
└──────────────────┘   → écrivent state + events ──────┘
                         (la boucle continue)
```

Tout changement d'état passe par le même invariant : **state + event dans une seule
transaction Postgres**. Le worker ne fait jamais d'appel LLM dans une transaction ;
il écrit le résultat + l'event après coup.

---

## 2. Entités runtime (instanciées depuis le snapshot)

À la création d'un projet, le moteur lit le snapshot et matérialise :

| Entité               | Origine dans le template            | Rôle |
|----------------------|-------------------------------------|------|
| `certification_projects` | meta + réponses de scoping      | Racine ; porte le snapshot JSONB et sa version |
| `evidence_items`    | evidenceTypes × applicabilité évaluée  | Une ligne par élément de preuve exigé ; porte statut, sous-statut, fenêtre temporelle résolue en dates |
| `requirement_states`   | requirements × applicabilité évaluée | Statut **dérivé** (jamais écrit à la main) |
| `documents` / `document_versions` | —                     | Fichier S3 + markdown anydoc en JSONB + contentHash ; un remplacement crée une nouvelle version, jamais d'écrasement |
| `evidence_document_links` | qualification + choix humain      | N-N document_version ↔ evidence_item |
| `data_records`       | dataTypes (scope entity/project)    | Enregistrements JSONB validés contre les `fields` du dataType ; alimentés par formulaire, connecteur ou API |
| `project_document_attachments` | —                         | Périmètre documentaire du projet : porte d'entrée explicite depuis le lake (ou upload direct) |
| `project_data_grants` | dataTypes scope=entity requis      | dataTypes d'entité accessibles au projet (consentis à la création, modifiables) |
| `review_tasks`       | politique humanReview               | File de revue humaine |
| `events`             | —                                   | Log append-only + outbox |

L'applicabilité est ré-évaluable à tout moment (scoping modifié) : le moteur
recalcule l'ensemble des evidence_items attendues et fait un **diff** — création
des manquantes, passage en `not_applicable` des sortantes (jamais de suppression :
l'historique est une feature).

---

## 3. Le log d'événements (cœur du système)

### 3.1 Table unique = event log + outbox

```sql
CREATE TABLE events (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq            bigserial UNIQUE,          -- ordre total, curseur de dispatch
  type           text NOT NULL,             -- ex: 'evidence.analysis.completed'
  schema_version smallint NOT NULL DEFAULT 1,
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  workspace_id   uuid NOT NULL,
  project_id     uuid,
  actor          jsonb NOT NULL,            -- {kind:'user'|'system'|'worker', id?}
  correlation_id uuid NOT NULL,             -- fil d'une chaîne causale (ex: un upload)
  causation_id   uuid,                      -- event parent direct
  payload        jsonb NOT NULL,
  dispatched_at  timestamptz               -- NULL = pas encore poussé vers BullMQ
);
CREATE INDEX ON events (dispatched_at) WHERE dispatched_at IS NULL;
CREATE INDEX ON events (project_id, seq);
```

Une seule table joue les deux rôles : pas de double écriture, pas de
désynchronisation possible. `correlation_id` permet de reconstituer toute la
chaîne "upload → conversion → qualification → analyse → verdict → recompute"
— c'est l'audit trail vendable.

### 3.2 Dispatcher

Un process léger (dans le worker) boucle :

```
SELECT ... FROM events WHERE dispatched_at IS NULL
ORDER BY seq LIMIT 100 FOR UPDATE SKIP LOCKED
```

Pour chaque event, il consulte la **carte de souscriptions** (type → handlers)
et enqueue un job BullMQ par handler avec `jobId = '<handler>:<eventId>'`.
BullMQ déduplique par jobId : un event redispatché (crash entre enqueue et
`dispatched_at`) ne produit **jamais** un second job. Puis `dispatched_at = now()`.

Réveil : polling 500 ms + `LISTEN/NOTIFY` en optimisation (le polling seul
suffit au MVP ; NOTIFY réduit juste la latence).

### 3.3 Catalogue d'événements (générique)

Convention `domaine.objet.action`, payloads minimaux (des ids + le delta, pas
des objets complets — les handlers relisent l'état frais en base).

```
project.created                      project.scoping.updated
project.phase.changed                        (préparation ⇄ maintien)

document.uploaded                    document.version.created
document.conversion.completed        document.conversion.failed
document.qualification.completed     document.qualification.failed
evidence.document.linked                evidence.document.unlinked

evidence.instantiated                   evidence.activated        (fenêtre temporelle)
evidence.invalidated                    evidence.expired          (validityDays dépassé)
evidence.analysis.requested             evidence.analysis.completed
evidence.analysis.failed                evidence.status.changed

review.requested                     review.completed

requirement.status.changed             certification.status.changed

data.record.changed                  (created/updated/deleted, payload:
                                      {dataTypeKey, recordId, changedFields})
data.synced                          (résumé d'un run de connecteur, plus tard)
```

Chaque event porte `schema_version` : on ne modifie jamais un schéma de payload,
on incrémente. Les payloads des events d'analyse embarquent la **provenance**
complète : `{ validatorKey, promptKey, promptVersion, model, contentHash,
costTokens }` — c'est ce qui rend chaque verdict reproductible et auditable.

---

## 4. Machines à états

### 4.1 Élément de preuve (statut commun, écrit uniquement par le moteur)

```
inactive ──(fenêtre atteinte)──▶ expected ──(doc lié)──▶ analyzing
                                    │                       │
                                    │     ┌── conform ◀── auto-accept ┤ verdict
   (invalidation)                   │     │                           │
  conform/anomaly ──▶ stale ────────┼─────┘   pending_review ◀────────┤ (humanReview
                                    │              │            =always ou anomalie)
                                    │        (revue humaine)
                                    │          │        │
                                    │       conform   anomaly
                                    │
                                    └──(evidence.attested)──▶ conform | anomaly
                                       attestation humaine, sans LLM
                                          │
                             (validityDays dépassé) ──▶ obsolete ──▶ expected
```

États : `inactive`, `expected`, `analyzing`, `pending_review`, `conform`,
`anomaly`, `stale`, `obsolete`, `not_applicable`. Le sous-statut (défini par
le template) est un champ libre à côté, jamais dans la machine.

Transitions **uniquement** via handlers d'events — l'API n'écrit jamais un
statut d'élément directement. Une revue humaine émet `review.completed`, et
c'est le handler qui transitionne.

#### Attestation humaine : `expected → conform | anomaly`

Sans elle, un élément sans contenu analysable est un **cul-de-sac définitif** :
scan non convertible, conversion en échec, ou exigence qui ne sera jamais servie par un
document (entretien, observation terrain, locaux, mise en situation — le cas
normal sur une norme de système de management comme ISO 14001). L'élément
resterait `expected` à vie, l'exigence `pending` à vie, et **aucune action
utilisateur ne pourrait la débloquer** : la seule entrée humaine dans la
machine était `pending_review`, qui n'est atteignable qu'après une analyse.

Un humain émet donc `evidence.attested` (payload : décision, auteur, note, et la
sévérité si le référentiel en déclare une). Le handler transitionne — l'API
n'écrit toujours pas le statut. Aucun validateur, aucun appel LLM, aucun coût.
C'est le mode de preuve de premier rang des evidenceTypes `kind: attestation`, et
la porte de sortie des autres kinds quand le contenu est illisible.

**Garde-fou non négociable : attestée ≠ vérifiée.** L'élément porte sa marque
d'attestation (auteur, date), et la readiness la ventile séparément —
« 24 exigences satisfaites, dont 5 sur attestation manuelle non vérifiée ».
Sans cette ventilation, l'utilisateur coche sa checklist en vert tout seul et
arrive à l'audit rassuré à tort : exactement le mode d'échec contre lequel la
métrique `anomalyRecall` est censée protéger.

#### Gradation des écarts

Un verdict `anomaly` peut porter une **sévérité**, dont l'échelle est déclarée
par le référentiel (`meta.nonConformitySeverities` : Qualiopi majeure/mineure,
ISO 14001 majeure/mineure/observation). Aucune de ces clés n'existe dans le
runtime : il lit le snapshot, compte, et applique `blocking`. Échelle vide =
toute anomalie est bloquante (comportement d'avant, inchangé).

### 4.2 Exigence et certification : dérivées, jamais stockées comme vérité

`requirement_states.status` est une **projection pure** :

```
status = f(sufficiencyExpr du snapshot, statuts des evidence_items)
       ∈ { not_applicable, pending, at_risk, satisfied }
```

`satisfied` = l'expression ET/OU est vraie avec des éléments `conform`.
`at_risk` = au moins un élément requis en `anomaly`/`stale`/`obsolete`.
Le handler `recompute` est déterministe, idempotent et gratuit (zéro LLM) —
il peut tourner cent fois sans risque. Le statut de certification agrège les
exigences (compteurs + % de readiness) selon la même logique.

La readiness est **ventilée**, pas réduite à un pourcentage :

```
readiness = {
  satisfied, atRisk, pending, notApplicable,
  attested,             // satisfaits par attestation humaine — NON vérifiés
  byAnomalySeverity,    // { "majeure": 0, "mineure": 3, ... } selon le snapshot
  computedAt
}
```

`attested` et `byAnomalySeverity` sont les deux compteurs qui empêchent la
readiness de mentir : le premier sépare ce qu'un humain a déclaré de ce que le
système a vérifié, le second permet d'exprimer une décision de certification
graduée (« zéro écart bloquant, les autres sous plan d'action ») sans coder la
moindre règle de référentiel dans le runtime.

Corollaire précieux : **toutes les projections sont reconstructibles** depuis
le log d'events + les snapshots. Un bug de recompute se corrige en rejouant,
pas en réparant des données à la main.

---

## 5. Pipeline documentaire

```
document.uploaded
  → [convert]  anydoc → markdown stocké (JSONB) + contentHash
               ├─ ok  → document.conversion.completed
               └─ ko/flag off → document.conversion.failed
                                → review_task "conversion impossible"
  → [qualify]  LLM classe le markdown dans un documentType du snapshot
               (les qualificationHints du template nourrissent le prompt)
               → propose des liens vers les evidence_items compatibles
               → confiance haute : liens créés (evidence.document.linked)
                 confiance basse : review_task "confirmer le type"
  → [analyze]  par evidence_item liée : pipeline de validators du template
               → verdict → evidence.status.changed → recompute
```

La conversion est derrière l'interface `DocumentConverter` (adapter anydoc,
kill switch par variable d'env comme convenu). Le markdown est stocké une fois
par version de document et réutilisé à chaque ré-analyse : on ne reconvertit
jamais un contenu inchangé.

**Point de passage unique du contexte LLM.** Une seule fonction du worker
assemble le contexte d'une analyse (`assembleEvidenceContext`) : versions de
documents **liées** à l'élément (épinglées), data_records des dataTypes
**accordés** au projet, scoping, snapshot — rien d'autre n'est atteignable,
par construction. Toute requête LLM du système (analyse, qualification) passe
par ce goulot ; il n'existe aucun autre chemin de code qui lise le lake. La
provenance du verdict enregistre les ids + hashes de tout ce qui a été lu
(`contentHash` par document, `dataHash` du contexte données) : on peut prouver
a posteriori ce qu'un verdict a vu — et rien que ça. C'est la matérialisation
du "snapshot du data lake" : un verdict est épinglé sur des versions et des
hashes précis, et quand le lake bouge, l'écart entre le hash épinglé et l'état
courant est exactement ce que le résolveur d'invalidation recalcule.

---

## 6. Invalidation et re-validation (le "vérifié à chaque changement")

Le **résolveur d'invalidation** est un handler unique, abonné aux events
déclencheurs (`document.version.created`, `data.record.changed`,
`project.scoping.updated`). Il calcule l'ensemble des éléments périmés :

1. **Graphe dérivé du template** (le cas nominal, zéro déclaration manuelle) :
   - document remplacé → evidence_items liées via `evidence_document_links` ;
   - `data.record.changed` → evidence_items dont le evidenceType déclare un
     `dataBinding` (evidence ou context) sur ce dataType.
2. **Règles explicites du snapshot** (`invalidationRules`) : les cas
   transverses uniquement — un champ précis qui invalide large (raison
   sociale → `all`), les effets de bord du scoping.

La propagation ascendante (élément → exigence → groupe → certification)
n'est **pas** de l'invalidation : c'est le recompute (projection dérivée,
§4.2), déclenché par `evidence.status.changed`. Elle est automatique, gratuite
et n'appelle jamais le LLM — seule la couche élément consomme des analyses.

Pour chaque élément touché : `evidence.invalidated` → statut `stale` →
`evidence.analysis.requested`. Deux garde-fous de coût :

**Coalescence.** Les jobs d'analyse sont enqueués avec un délai (60 s) et
`jobId = 'analyze:<evidenceItemId>'` : cinq modifications en une minute ne
produisent qu'une analyse, sur l'état final. Le job relit toujours l'état
frais au moment de l'exécution — jamais le payload de l'event.

**Cache de verdicts.** Clé = `(contentHash, validatorKey, configHash,
promptVersion, model)`. Une invalidation "large" (scope `all`) qui retombe sur
des contenus inchangés rejoue les verdicts en cache au lieu de rappeler le
LLM. Le changement de raison sociale ré-analyse réellement ; un recompute de
masse après migration ne coûte rien.

Budget : compteur de tokens/coût par projet, seuil configurable ; dépassement
→ les analyses passent en attente + alerte backoffice (jamais d'arrêt
silencieux).

---

## 7. Temps (fenêtres, récurrences, expirations)

Un scheduler quotidien (BullMQ repeatable job) balaie les evidence_items et
compare aux `temporalRules` résolues en dates à l'instanciation :

- fenêtre atteinte → `evidence.activated` (inactive → expected) + alerte,
- `validityDays` dépassé → `evidence.expired` (→ obsolete → expected),
- récurrence due (`annual`, `perDelivery`) → nouvelle occurrence attendue.

`perDelivery` s'appuie sur les données de prestations (`data.*`, connecteurs)
— tant qu'elles n'existent pas, la récurrence est déclenchable manuellement.
Le scheduler n'écrit rien directement : il émet des events, comme tout le monde.

---

## 8. Fiabilité des handlers (règles non négociables)

1. **Idempotence** : `jobId` dérivé de l'event (ou de la cible pour les jobs
   coalescés). Un handler relancé produit le même résultat.
2. **Retries** : backoff exponentiel (5 tentatives, 30 s → 15 min). Les
   erreurs LLM transitoires (429, timeout) sont retryables ; les erreurs de
   contenu ne le sont pas → verdict `error` + review_task.
3. **DLQ** : après épuisement, event `*.failed` + review_task + visibilité
   backoffice. Un élément ne reste jamais en `analyzing` fantôme : un balayage
   horaire repasse en `stale` toute analyse sans issue au-delà d'un TTL.
4. **Concurrence par queue** : `convert` (CPU, concurrency haute), `analyze`
   (LLM, concurrency basse + rate limit provider), `recompute` (illimité),
   `housekeeping` (scheduler). Quatre queues BullMQ, un seul process worker
   au départ — la séparation en processus viendra si besoin, sans changement
   de code.
5. **Ordering** : pas d'ordre global garanti entre handlers ; chaque handler
   relit l'état courant en base (les events signalent, l'état fait foi).
   Les écritures concurrentes sur un même élément sont sérialisées par un
   verrou applicatif (`SELECT ... FOR UPDATE` sur la evidence_item).

---

## 9. Frontière de généricité (checklist de revue de code)

- Le runtime importe le **schéma** du template, jamais un template.
- Aucun `switch` sur une clé de certification, d'exigence ou d'élément de preuve.
- Toute logique spécifique vit dans : le template (data), les prompts
  (fichiers versionnés référencés par `promptKey`), ou le registry de
  validators (code générique configuré par le template).
- Les events ne contiennent aucune clé métier en dur — uniquement des ids
  d'instances et des refs issues du snapshot.
- Ajouter une certification = écrire un template + ses prompts. Zéro déploiement
  de code si les validators existants suffisent.

---

## 10. Ce que ce design remet à plus tard (assumé)

- Les connecteurs comme *source* de data_records (la mécanique data_records +
  `data.record.changed` + invalidation dérivée est en place dès le MVP via les
  formulaires ; les connecteurs ne feront qu'alimenter les mêmes tables).
- LISTEN/NOTIFY (optimisation de latence du dispatcher).
- Séparation des workers en processus dédiés par queue.
- Migration inter-versions de templates (outillage séparé, consomme le même
  log d'events pour le diff).
