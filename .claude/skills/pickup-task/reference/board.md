# Le tableau — modèle, statuts, nommage

Lu au besoin depuis `SKILL.md`. Ce qui est ici est le *pourquoi* et le détail ;
la procédure vit dans le skill.

## Qui écrit quoi

| Où | Rôle | Qui écrit |
|---|---|---|
| **corps** de l'issue | contenu authored : critère d'acceptation, chemin de démo, périmètre, hors périmètre | l'**humain**, depuis GitHub — le skill ne le réécrit jamais |
| **labels** | statut, epic, priorité, attente humaine | le skill, via `board.sh` |
| **commentaires** | le fil : pickup, cadrage, branche, PR | le skill, via `board.sh` |
| marqueur `deps=` du corps | le graphe de dépendances | l'humain — ou `board.sh dep`, sur demande explicite |

Le label `status:blocked` est une **projection** que le skill écrit en passant,
jamais une source de vérité qu'il lit. La file est un calcul (SKILL §4).

## Statuts canoniques

`ready`, `inProgress`, `inReview`, `blocked`, `done`.

- `ready` / `inProgress` / `inReview` / `blocked` = label `status:<statut>` sur
  une issue **ouverte** ;
- `done` = issue **fermée**, sans label de statut ;
- une issue ouverte sans label de statut est lue comme `ready` (`doctor` le
  signale).

## Dépendances

`dependsOn` de T = les tâches qui **bloquent** T. Elles vivent dans le corps de
l'issue en ids de tâche — `<!-- backlog: deps=CORE-3,S1-1 -->` — parce qu'un id
reste lisible dans un nom de branche et un message de commit, là où un numéro
d'issue ne dit rien.

Le graphe est du **design de backlog** : il appartient à l'humain. `board.sh
dep` existe pour exécuter une demande explicite, pas pour « corriger » ce qu'on
croit manquant. Une dépendance que le cadrage révèle se **signale**.

## Epics

Un epic est une **issue chapeau** portant le label `epic` ; `epic:E<n>` rattache
chaque tâche au sien. Les issues d'epic — comme celles portant `documentation` —
sont exclues du tableau par `labels.exclude` : jamais prenables. C'est du
chapeau humain.

## La projection sur le GitHub Project

Un humain veut voir des colonnes ; GitHub ne dessine pas de kanban depuis des
labels. On alimente donc un GitHub Project (v2) en **projection** — jamais en
source. C'est la même règle que le moteur du produit applique à l'arbre : un
statut dérivé ne se stocke pas, et s'il est stocké quelque part, c'est une
copie qu'on recalcule, pas une vérité qu'on relit.

| | Le tableau (issues + labels) | Le GitHub Project |
|---|---|---|
| rôle | **la** source de vérité | une vue |
| qui écrit | `board.sh`, et lui seul | `project.sh`, depuis le tableau |
| qui lit pour décider | `queue`, `doctor`, la réconciliation | **personne** |
| en panne | plus rien ne marche | le tableau continue, la vue prend du retard |

La correspondance vit dans `.claude/board.json` (`project.columns`), pas dans
le code :

| Statut du tableau | Clé de `project.columns` (la colonne est sa valeur) |
|---|---|
| `ready` | `ready` |
| `inProgress` | `inProgress` |
| `inReview` | `inReview` |
| `blocked`, ou le label `attente-humain` quel que soit le statut | `blocked` / `awaitingHuman` |
| `done` | `done` |

Deux garde-fous, et ils portent tout le reste :

1. **Une colonne `terminal` appartient à l'humain.** Elles sont listées
   dans `project.terminal` (souvent vide) : une colonne qui y figure
   n'est jamais écrite par un skill, et une carte qui s'y trouve n'en sort
   jamais — ni par `place`, ni par `sync`. `done` (colonne `project.columns.done`) est ce que
   le skill sait constater : la PR est mergée.
2. **Une projection en panne ne casse rien.** `board.sh` appelle `place` en
   best-effort et avale l'échec : un jeton sans le scope `project`, un réseau
   coupé, une colonne renommée à la main — la transition du tableau passe
   quand même. La dérive se rattrape entière au `sync` suivant, que la
   réconciliation lance à chaque invocation (SKILL §2).

Le champ de priorité (`project.fields.priority`, un nombre — un champ liste
existant reste à l'humain) et le champ d'epic (`project.fields.epic`) suivent le même chemin, depuis les labels `priority:<n>`
et `epic:E<n>` : ils rendent le tableau triable et groupable, ils ne décident
de rien. Les issues hors tableau (epics, doc) ne sont **pas** touchées : leur
carte reste où l'humain l'a mise.

Installation et bloc de config : `setup.md` §3 bis.

## Coût : lis largement, écris peu

GitHub ne rationne pas la lecture : 5 000 requêtes/heure, plus un pot **séparé**
de 500 créations/heure (commentaires compris, 80/minute). Un pickup complet
coûte ~15 lectures et ~8 écritures.

- **Tout le tableau tient en une lecture** : `board.sh` fait un seul
  `gh issue list` et calcule le reste en local. Cache de quelques secondes ;
  **toute écriture l'invalide**, et `claim` / `status` relisent frais.
- **L'état n'est dans aucun checkout** : rien à ignorer dans `git status`, ce
  qui rend les restacks sûrs et permet à plusieurs checkouts de partager le
  même tableau.
- **Qui fait foi** : le corps de l'issue sur le contenu, `gh pr` sur les PR, les
  labels sur l'état. Label `inReview` contre PR mergée → c'est la PR qui a
  raison (SKILL §2).
- **Une écriture par transition** sur le tableau, plus une sur la carte. La
  projection ne relit rien : `place` prend l'attribut dans le cache déjà en
  main. Le `sync` complet coûte une lecture des issues, une lecture du projet,
  et **seulement les cartes qui ont bougé**.
- **Deux sessions** sont *détectées* par le verrou du claim (SKILL §5), pas
  empêchées : le worktree isole les fichiers, jamais le tableau.

## Contrat de nommage tâche ↔ PR

On le dit **trois fois**, parce que chaque canal a son mode de panne :

| Où | Forme | Pourquoi |
|---|---|---|
| corps de PR | `Closes #<n>` | le seul canal **actif** : ferme l'issue au merge |
| nom de branche | `feat/S1-1-post-projects-transaction` | ce que relit `pr-state.sh` en premier |
| trailer de **chaque** commit | `Backlog: S1-1` | survit au squash-merge |
| titre de PR | `S1-1 · POST /projects : …` | second canal pour `pr-state.sh` |

Le titre de l'**issue** porte le même id : `<ID> · <titre>`. Une issue sans ce
préfixe n'existe pas pour `board.sh`.

**`Closes #N` ne ferme l'issue que si la PR est mergée dans la branche par
défaut.** Une PR empilée ne ferme rien au merge : c'est pourquoi la
réconciliation (SKILL §2) reste le filet et écrit `done` elle-même.

Vérifiable à tout moment : `scripts/pr-state.sh --task S1-1`.
