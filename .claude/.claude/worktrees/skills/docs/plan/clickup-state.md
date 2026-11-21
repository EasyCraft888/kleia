# État du board ClickUp — reprise

**Liste** : QualiControl · `901521770893`
`https://app.clickup.com/90152435697/v/l/li/901521770893`
**Espace** : `901510352483` · **Workspace** : `90152435697`

**Interrompu le 2026-08-23** : quota du MCP ClickUp épuisé après ~45 écritures
(`RATE_LIMIT_EXCEEDED`, `retryAfter` ≈ 85 147 s ≈ 23 h 40, **lectures comprises**).
Rien n'a été réécrit sur ClickUp depuis.

> **Mis à jour le 2026-08-24**, sans un seul appel ClickUp : tout ce qui suit est
> établi depuis `backlog.md`, `git` et `gh`. Les IDs et les compteurs de tâches
> *créées* datent donc du 23/08 ; les statuts réels sur le board peuvent avoir
> bougé depuis (une autre session travaille dessus, cf. §En cours).

## Qui fait foi, maintenant qu'il y a deux tableaux

| Sujet | Source de vérité |
|---|---|
| contenu des tickets, dépendances | **`backlog.md`** (même dossier), écrit à la main |
| état des PR, merges | **`gh`** |
| board distant (statuts ClickUp) | ClickUp, alimenté par le skill `pickup-task` |
| miroir local (statuts, journaux) | `docs/plan/backlog.state.json`, alimenté par `pickup-task-local` — **hors git, propre à la machine**, reconstructible (`backlog-init.sh`) |

Les deux tableaux dérivent du même markdown et peuvent diverger : ni l'un ni
l'autre n'arbitre. En cas de doute, c'est `backlog.md` + `gh`.

## En cours au 2026-08-24

| Ticket | Où il en est | Ne pas |
|---|---|---|
| **T0-1** (`86cb8vwna`) | **en revue** — PR #1 ouverte, branche `feat/CU-86cb8vwna-monorepo-scaffold` | ne pas rouvrir : le scaffold est livré, il attend le merge |
| **T0-2** (`86cb8vwp9`) | **en cours dans une autre session** — branche `feat/CU-86cb8vwp9-lint-boundaries`, empilée sur celle de T0-1 | **ne pas la prendre, ne pas la déplacer, ne pas toucher à sa branche** |

Toute autre session (fenêtre, agent, `--drain`) doit considérer T0-2 comme
prise : le prochain candidat de la file est ailleurs (T0-3 est *aussi* enfant de
stack de T0-1 et redevient prenable dès que T0-1 est en revue, ce qui est le cas).

Au merge de T0-1, les deux branches empilées (T0-2 et toute suivante) doivent
redescendre sur `main` — `scripts/restack.sh --auto` côté skill.

## Fait sur le board distant (au 23/08)

- ✅ 12 epics (tâches parentes)
- ✅ 33 issues (en sous-tâches de leur epic), avec description, priorité et
  estimation
- ❌ **0 dépendance créée** — le board distant n'a toujours aucune relation de
  blocage
- ❌ 36 issues restantes (69 au total dans `backlog.md`, dont D-9 et D-10 ajoutées
  après l'insertion)

## Reprise en 3 étapes (quand le quota le permettra)

1. créer les 36 issues manquantes (§Restant) ;
2. créer les ~90 dépendances (§Dépendances) — `type: "waiting_on"`,
   `task_id` = la tâche bloquée, `depends_on` = celle qui la libère ;
3. passer en `bloqué` toute tâche ayant ≥1 dépendance amont non `achevé`.

Le contenu de chaque ticket est dans `backlog.md`. Rien de tout ça n'est
bloquant pour avancer : `pickup-task-local` calcule la même file sans ClickUp.

## Statuts de la liste

| Rôle `pickup-task` | Statut ClickUp | Rôle `pickup-task-local` |
|---|---|---|
| `ready` | `à faire` | `ready` |
| `inProgress` | `en cours` | `inProgress` |
| `inReview` | `en revue` ✅ *(ajouté le 23/08)* | `inReview` |
| `blocked` | `bloqué` ✅ *(ajouté le 23/08)* | `blocked` |
| `done` | `achevé` | `done` |

Les 5 rôles sont couverts. `.claude/clickup.json` est écrit avec ces valeurs ;
la version locale n'a pas de mapping (les clés canoniques sont les statuts).

⚠️ **À confirmer au premier appel API** : la casse exacte de `bloqué`. Les quatre
autres statuts sont en minuscules côté API (`à faire`, `en cours`…) même si
ClickUp les affiche capitalisés — `bloqué` a été écrit sur cette hypothèse, sans
avoir pu être relu (quota). Si `clickup_get_list` renvoie autre chose, corriger
`.claude/clickup.json`.

## Épiques

| Epic | ID |
|---|---|
| E0 — Décisions bloquantes & dé-risquage | `86cb8vwfk` |
| E1 — T0 : scaffold & garde-fous outillés | `86cb8vwfw` |
| E2 — T1 : upload → conversion → outbox → dispatcher | `86cb8vwg4` |
| E3 — T2 : template → projet → recompute → attestation | `86cb8vwgc` |
| E4 — T3 : périmètre → qualification → liens | `86cb8vwgg` |
| E5 — T4 : analyse → verdict ancré → revue | `86cb8vwh0` |
| E6 — T5 : données typées → invalidation → cache | `86cb8vwhw` |
| E7 — T6 : temporel → budget | `86cb8vwhz` |
| E8 — Prompts & évals (gate CI) | `86cb8vwj4` |
| E9 — Fronts (web + backoffice) | `86cb8vwj9` |
| E10 — Template Qualiopi (produit, pas runtime) | `86cb8vwjv` |
| E11 — Exploitation, RGPD, sécurité | `86cb8vwk2` |

## Issues créées (33)

| Issue | ID | Issue | ID |
|---|---|---|---|
| D-1 | `86cb8vwka` | T2-1 | `86cb8vwv1` |
| D-2 | `86cb8vwkf` | T2-2 | `86cb8vwvb` |
| D-3 | `86cb8vwkj` | T2-3 | `86cb8vwvt` |
| D-4 | `86cb8vwm2` | T2-4 | `86cb8vww1` |
| D-5 | `86cb8vwmd` | T2-5 | `86cb8vwwd` |
| D-6 | `86cb8vwmk` | T2-6 | `86cb8vwwh` |
| D-7 | `86cb8vwmr` | T2-7 | `86cb8vwx0` |
| D-8 | `86cb8vwn2` | T3-1 | `86cb8vwx9` |
| T0-1 | `86cb8vwna` | T3-2 | `86cb8vwxf` |
| T0-2 | `86cb8vwp9` | T3-3 | `86cb8vwxv` |
| T0-3 | `86cb8vwqr` | T3-4 | `86cb8vwyv` |
| T0-4 | `86cb8vwqz` | T3-5 | `86cb8vwz1` |
| T0-5 | `86cb8vwrc` | T3-6 | `86cb8vwz5` |
| T1-1 | `86cb8vwrn` | T4-1 | `86cb8vwzg` |
| T1-2 | `86cb8vwt4` | | |
| T1-3 | `86cb8vwtq` | | |
| T1-4 | `86cb8vwu0` | | |
| T1-5 | `86cb8vwu9` | | |
| T1-6 | `86cb8vwum` | | |

## Restant à créer (36)

| Issue | Epic parent |
|---|---|
| **D-9, D-10** *(créées après l'insertion, déjà tranchées → à créer directement `achevé`)* | `86cb8vwfk` |
| T4-2, T4-3, T4-4, T4-5, T4-6 | `86cb8vwh0` |
| T5-1, T5-2, T5-3, T5-4, T5-5, T5-6 | `86cb8vwhw` |
| T6-1, T6-2, T6-3, T6-4 | `86cb8vwhz` |
| EV-1, EV-2, EV-3, EV-4 | `86cb8vwj4` |
| FR-1 … FR-8 | `86cb8vwj9` |
| QP-1, QP-2, QP-3 | `86cb8vwjv` |
| OPS-1, OPS-2, OPS-3, OPS-4 | `86cb8vwk2` |

## Dépendances à créer (« X est bloqué par … »)

**Régénéré le 24/08 depuis `backlog.md`** (`jq` sur `backlog.state.json`) : ce
bloc est une **copie dérivée**, il ne se corrige pas à la main — on corrige
`backlog.md`, puis on rejoue `backlog-init.sh`.

```
D-1 … D-10 ← (aucune)
T0-1  ← D-9
T0-2  ← T0-1
T0-3  ← T0-1
T0-4  ← T0-3, D-1
T0-5  ← T0-2
T1-1  ← T0-4, D-1
T1-2  ← T1-1
T1-3  ← T1-1
T1-4  ← T1-3
T1-5  ← T1-4
T1-6  ← T1-4
T2-1  ← T0-1, D-2
T2-2  ← T2-1, T1-1
T2-3  ← T2-2
T2-4  ← T2-3
T2-5  ← T2-4
T2-6  ← T2-1
T2-7  ← T2-5, T2-6
T3-1  ← T2-3
T3-2  ← T3-1
T3-3  ← T3-1
T3-4  ← T3-3, D-5
T3-5  ← T3-4
T3-6  ← T3-5
T4-1  ← T2-1
T4-2  ← T0-5
T4-3  ← T4-1, T4-2, T3-3
T4-4  ← T4-3
T4-5  ← T4-4
T4-6  ← T4-5
T5-1  ← T2-3
T5-2  ← T5-1, T4-4
T5-3  ← T5-2
T5-4  ← T5-2
T5-5  ← T5-2
T5-6  ← T5-3, T5-4
T6-1  ← T2-5
T6-2  ← T4-4, D-8
T6-3  ← T6-2
T6-4  ← T6-1, T6-2
EV-1  ← D-4, D-5
EV-2  ← EV-1
EV-3  ← EV-2
EV-4  ← EV-3
FR-1  ← T1-2
FR-2  ← D-7, D-9, T1-2
FR-3  ← T1-6, FR-1
FR-4  ← T2-3
FR-5  ← T2-5
FR-6  ← D-6, T3-6, T4-5
FR-7  ← T2-2, D-9
FR-8  ← T6-3, D-8
QP-1  ← (aucune)
QP-2  ← QP-1, T2-1
QP-3  ← QP-2, EV-2
OPS-1 ← T1-6
OPS-2 ← OPS-1, D-8
OPS-3 ← D-4, D-5
OPS-4 ← T2-3, D-7
```

### Écarts avec la version du 23/08 — 7 lignes, à trancher

Le bloc précédent avait été écrit à la main et a divergé de `backlog.md`.
Quatre écarts sont des **ajouts au markdown** postérieurs (D-9) ; trois sont des
**dépendances qui ont disparu du markdown** et qui *semblent* réelles — si
c'est un oubli, corriger `backlog.md`, pas ce fichier.

| Ticket | 23/08 (à la main) | `backlog.md` (fait foi) | Lecture |
|---|---|---|---|
| T0-1 | aucune | `D-9` | ajout : i18n bilingue tranché avant le scaffold |
| FR-2 | `D-7, T1-2` | `D-7, D-9, T1-2` | ajout D-9 |
| FR-7 | `T2-2, FR-1` | `T2-2, D-9` | ajout D-9, **perte de FR-1** |
| T1-6 | `T1-4, T1-2` | `T1-4` | perte de T1-2 — l'E2E de T1 part pourtant de l'upload |
| T3-5 | `T3-4, T1-4` | `T3-4` | perte de T1-4 — la qualification lit du markdown converti |
| FR-4 | `T2-3, FR-1` | `T2-3` | perte de FR-1 — l'écran consomme le client API typé |
| FR-5 | `T2-5, FR-1` | `T2-5` | perte de FR-1, idem |

Aucun de ces écarts ne change la file *aujourd'hui* (tous ces tickets sont
bloqués plus haut de toute façon), mais T1-6 et T3-5 mordront à T1/T3.

## Progression réelle (source : `backlog.md` + `gh`)

- **achevées** : D-1, D-6, D-7, D-8, D-9, D-10 (marquées `✅ FAIT` dans le
  markdown) ;
- **en revue** : T0-1 (PR #1) ;
- **en cours** : T0-2 (autre session) ;
- **immédiatement prenables** : D-2, D-3, D-4, D-5, QP-1 (aucun amont) et T0-3
  (enfant de stack de T0-1, en revue).

⚠️ D-4 (accord écrit des OF) et D-5 (provider LLM sous DPA) sont des tâches
**humaines** — signature, contrat. Elles restent en tête de file et aucun agent
ne peut les fermer ; c'est le chemin critique produit (EV-1 → EV-3) qui attend
derrière.

## À nettoyer

`Tâche 1` (`86c8k25gw`), `Tâche 2` (`86c8k25gu`), `Tâche 3` (`86c8k25gv`) —
tâches de démo ClickUp préexistantes, laissées intactes.
