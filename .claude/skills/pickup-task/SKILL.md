---
name: pickup-task
description: Prend une tâche du backlog GitHub (issues du dépôt) de bout en bout — réconcilie les PR mergées, restacke les PR chaînées, calcule la file à partir des dépendances, claim la tâche, la fait cadrer par refine-task (dev sceptique + PM + tech lead), crée un git worktree dédié et sa branche (sur main ou empilée sur la PR amont), fait écrire les scénarios d'acceptation Gherkin par write-specs, délègue l'implémentation à l'agent coder, ouvre la PR et la fait relire par review-pr jusqu'au verdict conforme — en tenant à jour, à chaque transition, la vue kanban du GitHub Project. Utiliser quand l'utilisateur dit "prends la prochaine tâche", "pickup task", "attaque le ticket S1-1", "attaque l'issue #18", "vide la file du backlog", ou demande d'enchaîner les tâches du backlog.
argument-hint: [<taskId|#issue>] [--reconcile | --status | --drain] [--skip-refine] [--skip-specs] [--skip-review]
---

# pickup-task — du ticket GitHub à la PR GitHub

> **Cible GitHub** : le dépôt `.repo` de `.claude/board.json`
> (`REPO=$(jq -r .repo .claude/board.json)`) et le projet
> `.project.owner` #`.project.number`. Tout appel `gh issue|pr` passe
> `--repo "$REPO"`, tout `gh api` vise `repos/$REPO/…` — jamais un autre dépôt
> ni un autre projet.
>
> **Ce qui est propre au dépôt** vit dans `.claude/board.json` et nulle part
> ailleurs : `.commands.*` (install, check, test, acceptance…) pour les
> commandes, `.product.*` (context, decisions, acceptance) pour les documents
> qui font foi. Ce skill ne nomme aucune commande ni aucun chemin du produit.

Boucle : **réconcilier → choisir → claim → cadrer → brancher → spécifier →
implémenter → PR → relire → en revue**. Le tableau *est* le dépôt : une issue par tâche, les statuts en
labels, le fil en commentaires. Modèle et coût : `reference/board.md`.

Quatre règles portent le reste :

1. **La file est un calcul, pas un statut** (§4). Le label `status:blocked` est
   une projection qu'on écrit, jamais une vérité qu'on lit.
2. **Une PR en revue ne bloque plus personne** : la tâche dépendante démarre
   sur une branche **empilée**. Le merge reste humain, l'attente non.
3. **On ne code pas un ticket qu'on n'a pas cadré** (§6), et **on n'implémente
   pas ce qu'on n'a pas spécifié** (§7 bis) : le cadrage fige ce qu'on livre,
   les scénarios figent comment on saura que c'est livré.
4. **On ne laisse pas partir une PR qu'on n'a pas fait relire** (§8 bis). Le
   merge reste humain ; la relecture, non.

## Invocation

| Commande | Effet |
|---|---|
| `/pickup-task` | réconcilie, puis prend la tête de file |
| `/pickup-task S1-1` | réconcilie, puis prend cette tâche (`#18` marche aussi) |
| `/pickup-task --reconcile` | réconcilie et restacke seulement |
| `/pickup-task --status` | affiche file, stack et checkouts vivants ; ne modifie rien |
| `/pickup-task --drain` | enchaîne les tâches prenables (§9) |
| `--skip-refine` | saute le cadrage (§6) — sur demande explicite seulement, et le récap le dit |
| `--skip-specs` | saute les scénarios d'acceptation (§7 bis) — même règle |
| `--skip-review` | ouvre la PR et s'arrête, sans relecture (§8 bis) — même règle |

## 0. Préflight

```bash
.claude/skills/pickup-task/scripts/preflight.sh
```

Vérifie dépôt, `origin`, `gh`, `jq`, issues activées, quota, base à jour,
`.claude/board.json`, `board.sh doctor`, la projection sur le GitHub Project,
et les checkouts vivants. **En échec : arrête-toi.**

La projection, elle, ne bloque **jamais** : si elle est indisponible (scope
`project` absent, réseau), le préflight le dit en `warn` et le pickup continue.
Le tableau vit sans sa vue.

Un checkout principal sale ne bloque plus (le worktree isole, §7) mais reste un
signal : **ne stash rien, ne commite rien qui ne soit pas à toi**. Une tâche
absente du tableau = un titre d'issue sans préfixe `<ID> · ` ; corrige le titre,
n'invente pas de contournement.

## 1. Les deux scripts

`board.sh` pour le tableau, `worktree.sh` pour les checkouts. Tout passe par eux
— pas de `gh issue edit` improvisé, pas de label posé à la main.

Le **GitHub Project** n'est pas un troisième outil : c'est une projection que
`board.sh` alimente tout seul à chaque écriture. Tu ne déplaces jamais une
carte, tu changes le statut et la carte suit. Modèle : `reference/board.md`.

| Besoin | Commande |
|---|---|
| labels d'état (dépôt neuf) | `board.sh bootstrap [--dry-run]` |
| la file, avec verdict par tâche | `board.sh queue [--json]` |
| lire une tâche (méta + corps + fil) | `board.sh show <id>` |
| amonts / avals | `board.sh deps <id>` |
| lire / écrire les dépendances | `board.sh dep <id> [--set a,b \| --add x]` — **jamais de ta propre initiative** |
| lister par statut | `board.sh list --status inReview` |
| claim (c'est le verrou, §5) | `board.sh claim <id>` |
| transition | `board.sh status <id> <statut> -m "<raison>"` |
| noter branche / PR | `board.sh branch <id> <b>` · `board.sh pr <id> <url>` |
| écrire au fil | `board.sh comment <id> [-m "…" \| - <<'EOF'] [--kind cadrage\|cadrage-attente\|specs\|--human]` |
| relire le fil | `board.sh log <id>` |
| numéro d'issue | `board.sh num <id>` |
| cohérence du tableau | `board.sh doctor` |
| réaligner la vue kanban | `board.sh project sync` — jamais à la main sur GitHub |

## 2. Réconcilier

À chaque invocation, avant tout le reste. Pour chaque tâche `inReview`
(`board.sh list --status inReview`), retrouve sa PR (`pr-state.sh --task <id>`) :

| État de la PR | Ce que tu fais |
|---|---|
| mergée | `status <id> done -m "PR #<n> mergée"`, puis **restack ses enfants** (§3) |
| fermée sans merge | `status <id> ready -m "…"` (désassigne), `comment` qui explique, branche distante supprimée si orpheline |
| ouverte | rien. `CHANGES_REQUESTED` ou CI rouge → signale : c'est de l'attente humaine, pas de la file |
| aucune PR | anomalie : signale, ne déplace pas. En général un id absent du nom de branche et du titre |

Puis, une fois les transitions écrites, réaligne la vue :

```bash
scripts/board.sh project sync
```

Une lecture, et seulement les cartes qui ont bougé. C'est ce qui rattrape ce
qu'une projection en panne (ou une carte déplacée à la main sur GitHub) aurait
laissé filer — la projection étant best-effort, ce `sync` **est** son filet.
Une carte dans une colonne terminale (`.project.terminal` de `board.json`, vide aujourd'hui) n'est jamais reprise : elle
appartient à l'humain.

Une tâche fermée sans passer par `inReview` est `done` : ne la rouvre pas. Une
`inProgress` à nous, sans branche ni PR ni activité, est un pickup mort :
propose `ready`, ne le fais pas d'office. Une `inProgress` assignée à quelqu'un
d'autre ne te regarde pas. Le déblocage `blocked → ready` se fait au claim (§5),
pas en balayage.

## 3. Restacker après un merge

```bash
scripts/restack.sh --auto --base main                # détecte via gh
scripts/restack.sh --merged-branch <b> --base main   # ciblé
```

Pour chaque PR ouverte dont la base est mergée : `gh pr edit <n> --repo "$REPO" --base main`,
`git rebase --onto origin/main <dernier-commit-de-la-branche-mergée> <branche>`,
`git push --force-with-lease`.

**Conflit de rebase → arrêt net** : le script `--abort` et passe à la suivante ;
toi, tu écris un `comment` sur la tâche et tu le signales. Jamais de résolution
de conflit de restack en douce.

## 4. Choisir — la file est un calcul

```bash
scripts/board.sh queue [--json]
```

Le script applique cette table à chaque tâche `ready` ou `blocked`, et trie par
priorité (`priority:<n>`, absent = 5) puis numéro d'issue :

| État des amonts | `verdict` | Base de branche |
|---|---|---|
| aucun amont, ou tous `done` | `prenable` | `origin/main` |
| exactement un `inReview`, le reste `done` | `prenable-stack` (+ `stackedOn`) | la branche de la PR de cet amont |
| ≥ 2 `inReview` | `bloquée` | — |
| au moins un `ready` / `blocked` / `inProgress` | `bloquée` | — |
| label `attente-humain` | `attente-humain` | — |

Deux amonts non mergés, c'est un graphe, pas une pile : dis-le, ne bricole pas.
`attente-humain` se lève par `board.sh comment <id> --human -m "…"`, qui retire
le label et fait retomber le verdict.

Avant de déclarer prenable : candidate `blocked` mais prenable au calcul → le
`claim` la débloque (pas avant) ; candidate `ready` mais bloquée au calcul →
`status <id> blocked -m "<raison du queue>"`.

Branche d'un amont : `pr-state.sh --task <amont>` → `headRefName` (jamais le nom
reconstruit).

**Qui passe en premier** — priorité, puis enfant de stack, puis numéro d'issue :

| Situation | Comportement |
|---|---|
| tâche passée en argument | tu la prends après avoir vérifié son verdict ; sinon tu dis pourquoi et tu t'arrêtes |
| une seule prenable | tu la prends en l'annonçant |
| une tête nette | tu la prends **en disant pourquoi** |
| plusieurs à égalité | **tu demandes** : liste courte (id, titre, epic, position dans le stack), et tu attends |
| `--drain` | jamais de question — l'ordre tranche |

Une égalité départagée par le seul numéro d'issue est un tirage au sort : ne le
présente pas comme un choix motivé.

Refuse et explique si : tâche `inProgress` pour quelqu'un d'autre, périmètre en
« Hors périmètre MVP », ou ticket non-code qui engage l'humain. Une description
maigre n'est pas un motif de refus — c'est le cadrage qui le dira.

## 5. Claim

1. `board.sh claim <id>` — assigne, pose `status:inProgress`, écrit l'entrée
   `pickup`, et **refuse** si la tâche n'est pas `ready`/`blocked` (reprise
   assumée : `--resume`).
2. `board.sh comment <id> -m "🤖 pickup — base <base>, session <url>"`.
3. **Relis** : `claim` te dit si le claim n'est pas confirmé. Non confirmé =
   autre session → abandonne cette tâche, prends la suivante.

## 6. Cadrer — `refine-task`

Tool `Skill`, `args: "<id> --no-human"` en `--drain` ou en session autonome ;
sans `--no-human` si l'utilisateur est là.

| Verdict | Ce que tu fais |
|---|---|
| `figé` | tu continues (§7) ; **le cadrage est ton contrat, pas le ticket brut** |
| `en attente humain` | `status <id> blocked -m "cadrage en attente"`, **pas de branche**. Récap : les questions telles quelles. `--drain` → suivante ; sinon stop |
| `à redécouper` / `hors scope` | `status <id> ready -m "<verdict>"`. Stop (ou suivante). Tu ne découpes rien, tu ne réécris pas le corps de l'issue |

La réponse de l'humain s'enregistre par `board.sh comment <id> --human` : c'est
cette commande qui retire `attente-humain`. Un commentaire écrit à la main sur
GitHub ne le retire pas — si tu en trouves un, réponds-lui par un `--human` qui
le cite.

## 7. Worktree, branche, commits

```bash
git fetch origin
WT=$(scripts/worktree.sh create <id> --branch <prefix>/<id>-<slug> --base <base>)
scripts/board.sh branch <id> <prefix>/<id>-<slug>
cd "$WT"   # tout le code se passe ici, et nulle part ailleurs
```

Détail (nommage, reprise, ce que le worktree n'isole pas) :
`reference/worktree.md`.

Le worktree créé, **les scénarios d'acceptation s'écrivent avant le code**
(§7 bis) ; le reste de cette section décrit l'implémentation qui les passe au
vert.

**L'implémentation est déléguée à l'agent `coder`** (tool `Agent`,
`subagent_type: "coder"`). Il ne voit que ton message : le brief porte le
chemin absolu du worktree, la branche, le **cadrage figé intégral**, l'entrée
`specs` du fil, et ce que l'amont a réellement posé. Ce qui suit est ce que tu
mets dans ce brief — et ce sur quoi tu relis sa sortie.

**Repli** si `Agent type 'coder' not found` (les agents ne sont chargés qu'au
démarrage d'une session) : un `general-purpose` dont le message commence par
« Lis `.claude/agents/coder.md` et adopte-le intégralement… ». Dis-le dans le
récap.

- **Premier commit = impacts du cadrage sur les documents de design**
  (`.product.context`, `.product.decisions`), s'il y en a. Le design bouge
  avant le code, dans la même PR.
- **Tranche verticale** : toutes les couches nécessaires, et seulement
  celles-là. Le **critère d'acceptation** et le **chemin de démo** de l'issue
  sont le contrat.
- **DoD** : `.commands.check` vert, succès / échec / cas limite couverts,
  les règles non négociables de `CLAUDE.md` (s'il existe) et des documents de
  `.product.context` respectées, tout README, document de design ou doc
  utilisateur invalidé corrigé dans le même commit.
- **Le rouge existe déjà** (§7 bis) : l'implémentation le passe au vert, elle
  ne le réécrit pas. Un scénario qu'on assouplit pour passer est une régression
  déguisée — s'il te semble faux, ça se tranche, ça ne se contourne pas.
- Défaut de design découvert en chemin : corrige le document de
  `.product.context` concerné **et** consigne la décision sous
  `.product.decisions` dans le même commit, dis-le dans la PR. Pas de réunion bis,
  sauf si ça rouvre une décision du cadrage (alors `refine-task` sur ce point).
- Commits conventionnels, trailer `Backlog: <id>` sur **chaque** commit, plus
  les trailers du harness. Pas de `Closes #N` dans un commit — il appartient au
  corps de la PR.

Échec ou hors de portée : repasse la tâche en `ready`, écris un `comment` qui
dit ce qui bloque, pousse la branche, arrête-toi. **Jamais de tâche abandonnée
en `inProgress`.**

## 7 bis. Spécifier — `write-specs`

Le cadrage a figé **ce qu'on livre** ; les scénarios figent **comment on saura
que c'est livré**. Ils s'écrivent une fois le worktree créé (§7), et avant
la première ligne d'implémentation.

Tool `Skill`, `args: "<id>"`. Le skill vérifie ses trois portes lui-même
(outillage Gherkin, cadrage figé, worktree), fait écrire le `.feature` et son
spec par l'agent `qa-analyst`, prouve le rouge et commite.

| Verdict | Ce que tu fais |
|---|---|
| `écrits` | tu continues (§7, implémentation) ; **les scénarios sont le contrat** |
| `pas de scénario` (motivé) | tu continues : la tranche n'a pas de comportement observable, ses tests unitaires ordinaires suffisent. Le récap le dit |
| `outillage absent` | tu continues **sans** scénarios, et tu le signales franchement : le runner Gherkin a disparu du dépôt, le réadopter est sa propre tranche |
| `cadrage manquant` | anomalie — le §6 aurait dû le poser. Arrête-toi |

Ce skill n'écrit ni statut ni label : une entrée `kind: specs` au fil, et un
commit de tests rouges dans le worktree.

## 8. PR et handoff

```bash
git -C "$WT" push -u origin <branche>
gh pr create --repo "$REPO" --base <base> --title "<id> · <titre>" --body-file <fichier>
scripts/board.sh pr <id> <url>
scripts/board.sh status <id> inReview -m "PR #<n>"
```

`--base` = `main`, ou la branche de l'amont si la PR est empilée. Le corps :

1. `Closes #<n>` en première ligne (`board.sh num <id>`) — même sur une PR
   empilée : elle deviendra active au restack ;
2. **Cadrage** : le flux en une phrase, les décisions (Q → décision → qui), les
   hypothèses — copiés du fil, pas reformulés ;
3. ce que fait la tranche, comment la vérifier (commandes exactes), la DoD
   cochée, le test passé de rouge à vert ;
4. si empilée : `> ⛓️ PR empilée sur #<n> (<tâche amont>). À merger après elle.`

Termine par le footer imposé. **Ne saute pas `board.sh pr`** : c'est ce que
relit la réconciliation du prochain run.

**Ne rends pas le worktree ici** : la relecture va en avoir besoin. C'est §8 bis
qui le rend (`worktree.sh remove <id>`), ou toi, tout de suite, si
`--skip-review`.

Puis §8 bis. Le merge, lui, reste humain — quoi qu'il arrive.

## 8 bis. Relire — `review-pr`

Tool `Skill`, `args: "<id>"`. Le skill fait relire la PR par l'agent
`pr-reviewer` (qui dépose ses constats en commentaires inline sur GitHub),
filtre ce qui mérite correction, le fait traiter par l'agent `coder` dans un
worktree recréé, repousse, et relance une passe. Trois tours au plus.

| Verdict | Ce que tu fais |
|---|---|
| `conforme` | stop. La tâche reste `inReview` : elle attend son merge humain |
| `changements demandés`, borne atteinte | stop, et **dis-le** : les constats ouverts sont sur la PR, la tâche reste `inReview` |
| `contrat contesté` / `bloqué` | stop. Récap avec le diagnostic tel quel. Ne change pas le statut : ce n'est pas un échec de pickup, c'est une question ouverte |

La tâche ne quitte **jamais** `inReview` du fait de la relecture : ce statut dit
« il y a une PR à merger », et c'est encore vrai. Le worktree est rendu par ce
skill une fois tout poussé.

## 9. Mode `--drain`

- **une seule tâche en vol**, un worktree créé (§7) et rendu (§8 bis) par tâche ;
- `write-specs` (§7 bis) tourne normalement ; un verdict `outillage absent` ne
  stoppe pas le drain, il se signale une fois et la tâche continue ;
- `review-pr` (§8 bis) tourne avec sa borne de trois tours ; les constats
  ouverts au bout des tours ne stoppent pas le drain — ils restent sur la PR ;
- la PR empilée part de `origin/<branche-amont>`, pas du worktree de l'amont ;
- `refine-task` en `--no-human` : ce qui remonte met la tâche en `blocked` et on
  passe à la suivante. Le drain ne s'arrête pas sur une question, il s'arrête
  sur une **erreur** ;
- arrêt immédiat au premier échec ou préflight rouge ;
- borne `drain.maxTasksPerSession` (3), sauf consigne explicite ;
- récap après chaque tâche, pour que l'utilisateur puisse couper.

Au-delà de 3–4 niveaux de pile, chaque merge déclenche un restack complet :
dis-le au lieu d'empiler en silence. File qui se vide au fil des merges :
`/loop 30m /pickup-task --reconcile` (la réconciliation seule est sûre à
répéter ; la prise de tâche ne l'est pas).

## Récap de fin (toujours)

```
Réconcilié : <id> (PR #<n> mergée → #<issue> fermée) ; restack : PR #<m> → main
Pris       : <id> (#<issue>) — "<titre>"  [priorité <p>, enfant de stack de <amont>]
Cadrage    : figé — <q> questions (<x> produit, <y> archi), <t> tour(s) · impacts design : <documents>
Scénarios  : <k> écrits, rouges — <feature> (feature + spec, commit <sha>)
Worktree   : .claude/worktrees/<id> (créé, postCreate <durée> → rendu après la relecture)
Branche    : <prefix>/<id>-<slug> (base: origin/main, <c> commits)
PR         : https://github.com/<repo>/pull/<m> → inReview (Closes #<issue>)
Review     : 2 tours — 2 bloquants, 3 à corriger → conforme (8 commentaires inline)
Tableau    : <r> cartes replacées (<id> → Done, <id> → Ready)
File       : 8 prenables · 0 en attente humaine · 17 bloquées
Quota      : 4 812/5 000 lectures restantes cette heure
```
