---
name: pickup-task
description: Prend une tâche du backlog GitHub (issues du dépôt) de bout en bout — réconcilie les PR mergées, restacke les PR chaînées, calcule la file à partir des dépendances, claim la tâche, la fait cadrer par refine-task (dev sceptique + PM + tech lead), crée un git worktree dédié et sa branche (sur main ou empilée sur la PR amont), implémente, commit, ouvre la PR et passe la tâche en revue. Utiliser quand l'utilisateur dit "prends la prochaine tâche", "pickup task", "attaque le ticket T0-2", "attaque l'issue #23", "vide la file du backlog", ou demande d'enchaîner les tâches du backlog.
argument-hint: [<taskId|#issue>] [--reconcile | --status | --drain] [--skip-refine]
---

# pickup-task — du ticket GitHub à la PR GitHub

Le tableau **est le dépôt** : une issue par tâche, les statuts en labels, le
fil de la tâche en commentaires. Rien d'autre à synchroniser, rien à tenir à
jour en double, et une PR qui parle de son issue dans la langue de GitHub.

Boucle : **réconcilier → choisir → claim → cadrer → brancher → implémenter →
PR → en revue**.

Trois principes portent tout le reste :

1. **La file est un calcul, pas un statut.** Une tâche est prenable quand ses
   dépendances sont *au moins parties en revue*. Le label `status:blocked`
   existe pour l'œil humain ; c'est une **projection** que ce skill écrit en
   passant, jamais une source de vérité qu'il lit.
2. **Une PR en revue ne bloque plus personne.** La tâche dépendante démarre
   tout de suite, sur une branche **empilée** sur celle de sa dépendance
   (stacked PR). Le merge reste humain ; l'attente, non.
3. **On ne code pas un ticket qu'on n'a pas cadré.** Entre le claim et la
   branche, `refine-task` fait passer le ticket chez le dev sceptique, le PM et
   le tech lead. Un ticket qui ne se laisse pas figer ne se code pas — il
   remonte à l'humain.

## Invocation

| Commande | Effet |
|---|---|
| `/pickup-task` | réconcilie, puis prend la tâche en tête de file |
| `/pickup-task T0-2` | réconcilie, puis prend cette tâche (`#23` marche aussi) |
| `/pickup-task --reconcile` | réconcilie et restacke seulement, ne prend rien |
| `/pickup-task --status` | affiche la file, l'état du stack et les checkouts vivants, ne modifie rien |
| `/pickup-task --drain` | enchaîne les tâches prenables (§9) |
| `--skip-refine` | saute le cadrage — seulement si l'utilisateur le dit explicitement, et le récap le mentionne |

## 0. Préflight

```bash
.claude/skills/pickup-task/scripts/preflight.sh
```

Dépôt git, remote `origin`, `gh` authentifié, `jq` présent, issues activées
sur le dépôt, quota GitHub confortable, base à jour, `.claude/board.json`
valide, tableau cohérent (`board.sh doctor`), et **la liste des checkouts
vivants sur cette machine** (§7). **En échec : arrête-toi et rends la main.**

Un checkout principal **sale** n'est plus un blocage quand l'isolation est
activée : ton code n'y atterrira pas (§7). Ça reste un signal — c'est souvent
une autre session au travail. **Ne stash rien, ne commite rien qui ne soit pas
à toi**, et ne crée pas le remote toi-même.

Tâche du markdown sans issue → `board.sh sync` la crée (idempotent, ne touche
jamais au markdown). C'est aussi ce qui rattrape un backlog enrichi à la main.

## 1. Le tableau — des issues, un script

| Où | Rôle | Qui écrit |
|---|---|---|
| `docs/plan/backlog.md` | **contenu authored** : titre, description, DoD, epic, taille, `Bloqué par` | l'**humain** — ce skill ne le modifie jamais |
| les issues du dépôt | **tableau** : statut, assignee, fil, dépendances résolues | ce skill, via `board.sh` |

Deux scripts, deux domaines : `board.sh` pour le tableau (ci-dessous),
`worktree.sh` pour les checkouts (§7). Tout passe par eux — pas de `gh issue
edit` improvisé, pas de label posé à la main :

| Besoin | Commande | Piège |
|---|---|---|
| projeter le markdown dans les issues | `board.sh sync [--dry-run]` | **idempotent** : ne recrée pas une issue existante et ne réécrit pas son corps (sauf `--update-bodies`) |
| la file, avec verdict par tâche | `board.sh queue [--json]` | c'est **le calcul du §4**, déjà fait : `prenable`, `prenable-stack` (+ `stackedOn`), `attente-humain`, `bloquée` |
| lire une tâche (méta + corps + fil) | `board.sh show <id>` | |
| amonts / avals | `board.sh deps <id>` | le sens est explicite dans la sortie |
| lister par statut | `board.sh list --status inReview` | statuts canoniques, en anglais (voir plus bas) |
| claim | `board.sh claim <id>` | refuse si la tâche n'est pas `ready`/`blocked` — c'est le verrou (§5) |
| transition | `board.sh status <id> <statut> -m "<raison>"` | ne réécrit pas un statut déjà à la bonne valeur |
| noter branche / PR | `board.sh branch <id> <b>` · `board.sh pr <id> <url>` | ce sont des entrées de fil, pas des champs |
| commenter (= le fil de la tâche) | `board.sh comment <id> -m "…"` ou `… - <<'EOF'` | `--kind cadrage` / `cadrage-attente` / `--human` : ces kinds **font partie du protocole** (§4, §6) |
| relire le fil | `board.sh log <id>` | c'est là que vivent l'historique de pickup **et** le cadrage |
| numéro d'issue d'une tâche | `board.sh num <id>` | pour écrire `Closes #N` dans la PR |
| cohérence issues ↔ markdown | `board.sh doctor` | lancé par le préflight |

Statuts canoniques (pas de libellé à mapper) : `ready`, `inProgress`,
`inReview`, `blocked`, `done`. Leur représentation :

- `ready` / `inProgress` / `inReview` / `blocked` = label `status:<statut>` sur
  une issue **ouverte** ;
- `done` = issue **fermée**, sans label de statut. Une issue ouverte sans label
  de statut est lue comme `ready` (et `doctor` le signale).

**Sens des dépendances** : `dependsOn` de T = les tâches qui **bloquent** T.
Elles vivent dans le corps de l'issue, en **ids de backlog** — marqueur
`<!-- backlog: … deps=T0-1,D-9 -->` — parce qu'un id est stable alors qu'un
numéro d'issue dépend de l'ordre de création. La ligne lisible « Bloqué par :
#12 (T0-1) » n'est qu'un rendu, régénéré par `sync`. Le skill ne modifie
**jamais** `deps` : le graphe est du design de backlog, il appartient à
l'humain et s'édite dans `backlog.md`, puis se propage par `sync
--update-bodies`.

**Epics** : les epics sont des titres `# E<n>` du markdown, pas des tâches.
Ils deviennent des labels `epic:E<n>`, jamais des issues — rien à filtrer.

## 1 bis. Le tableau est distant — mais il est bon marché

Contrairement à un connecteur SaaS, GitHub ne rationne pas la lecture : **5 000
requêtes/heure** pour le token, et un pot **séparé** de 500 créations/heure
(commentaires compris, 80/minute). Un pickup complet coûte de l'ordre de 15
lectures et 8 écritures. Lis autant que tu veux ; c'est l'écriture qui se
compte, et elle n'est pas près du mur.

Mais ne confonds pas les niveaux :

- **le markdown fait foi sur le contenu**, `gh` fait foi sur les PR, l'issue
  fait foi sur l'état. Si l'issue dit `inReview` et que `gh pr` dit
  « mergée », c'est la PR qui a raison (§2).
- **tout le tableau tient en une lecture** : `board.sh` fait un seul
  `gh issue list` et calcule le reste en local. Un cache de quelques secondes
  évite de le relire dix fois dans la même étape ; **toute écriture
  l'invalide**, et `claim` / `status` relisent frais avant de décider.
- **l'état n'est dans aucun checkout** : plus de fichier JSON à ignorer, plus
  de transition qui salit `git status`. C'est ce qui rend les restacks sûrs, et
  ce qui permet à plusieurs checkouts de partager le même tableau sans conflit.
- **une écriture par transition**. Deux sessions restent détectées par le
  verrou du claim (§5), pas empêchées : le worktree (§7) isole les fichiers,
  jamais le tableau.

## 1 ter. Liaison tâche ↔ PR — le contrat de nommage

GitHub sait relier une PR à une issue, à condition qu'on le lui dise. On le lui
dit **trois fois**, parce que chaque canal a son mode de panne :

| Où | Forme | Pourquoi |
|---|---|---|
| corps de PR | `Closes #<n>` | le seul canal **actif** : ferme l'issue au merge |
| nom de branche | `feat/T0-2-lint-boundaries` | ce que relit `pr-state.sh` en premier |
| trailer de **chaque** commit | `Backlog: T0-2` | survit au squash-merge, qui concatène les messages |
| titre de PR | `T0-2 · Règle des dépendances lintée` | second canal de rattachement pour `pr-state.sh` |

**`Closes #N` ne ferme l'issue que si la PR est mergée dans la branche par
défaut.** Une PR empilée sur une autre branche ne ferme rien au merge : c'est
exactement pourquoi la réconciliation (§2) reste le filet, et pourquoi elle
écrit `done` elle-même quand GitHub ne l'a pas fait. Ne t'y fie pas, vérifie.

La correspondance est vérifiable à tout moment :
`scripts/pr-state.sh --task T0-2`.

## 2. Réconcilier — rattraper le réel

Aucun démon, aucun webhook : chaque invocation commence par rattraper le réel.
C'est deux lectures `gh`, donc bon marché — fais-le à chaque fois.

Pour chaque tâche en `inReview` (`board.sh list --status inReview`), retrouve
sa PR — `scripts/pr-state.sh --task <id>` :

- **mergée** → `board.sh status <id> done -m "PR #<n> mergée"` (l'issue peut
  déjà être fermée par `Closes` : la commande le dit et n'écrit rien), puis
  **restack ses enfants** (§3).
- **fermée sans merge** → `board.sh status <id> ready -m "PR #<n> fermée sans
  merge"` (le `status ready` désassigne), un `comment` qui explique, branche
  distante supprimée si orpheline.
- **ouverte** → on ne touche à rien. `CHANGES_REQUESTED` ou CI rouge : à
  signaler, c'est de l'attente humaine, pas de la file.
- **aucune PR** → anomalie : signale, ne déplace pas. C'est en général un id
  absent du nom de branche et du titre (§1 ter) : dis-le, c'est réparable à la
  main (`gh pr edit --title`).

Symétriquement, une tâche **fermée sans passer par `inReview`** (quelqu'un a
fermé l'issue depuis GitHub) est légitime : c'est `done`, point. Ne la
rouvre pas.

Une tâche en `inProgress` assignée à nous, sans branche ni PR et sans activité
récente, est un pickup mort : signale-la, propose `ready`, ne le fais pas
d'office. Une tâche `inProgress` assignée à **quelqu'un d'autre** ne te regarde
pas.

Le **déblocage** (`blocked` → `ready`) ne se fait pas ici en balayage : il se
fait au moment du claim (§5), sur la tâche que tu prends. Une projection
périmée ailleurs dans le tableau ne coûte rien — la file, elle, est calculée.

## 3. Restacker après un merge

Quand la PR d'une dépendance est mergée, les PR ouvertes **basées sur sa
branche** doivent redescendre sur `main` — sinon leur diff affiche les commits
de la dépendance, le merge devient illisible, et leur `Closes #N` ne ferme
toujours rien.

```bash
scripts/restack.sh --auto --base main            # détecte tout seul, via gh
scripts/restack.sh --merged-branch <b> --base main   # ciblé
```

`--auto` liste les PR ouvertes dont la base n'est pas `main`, et restacke
celles dont la PR de base est mergée. Pour chacune : `gh pr edit --base main`,
`git rebase --onto origin/main <dernier-commit-de-la-branche-mergée> <branche>`
(le SHA vient de la PR mergée, donc ça marche même si la branche a été
supprimée), `git push --force-with-lease`. GitHub retarge parfois tout seul
quand la branche est supprimée — on ne s'y fie pas.

**Conflit de rebase → on s'arrête net** : le script fait `--abort` et passe à
la suivante ; toi, tu écris un `comment` sur la tâche concernée et tu le
signales. Ne résous pas un conflit de restack en douce pendant que tu
travailles sur une autre tâche.

## 4. Choisir la tâche — la file est un calcul

```bash
scripts/board.sh queue          # lisible
scripts/board.sh queue --json   # exploitable
```

Le script applique exactement cette table à chaque tâche `ready` ou `blocked`,
et trie par **priorité** (label `priority:<n>`, absent = 5) puis **numéro
d'issue** (l'ordre de création reproduit l'ordre du markdown : D-* d'abord,
puis T0 → T6) :

| État des amonts | `verdict` | Base de branche |
|---|---|---|
| aucun amont, ou tous `done` | `prenable` | `origin/main` |
| exactement un en `inReview`, le reste `done` | `prenable-stack` (+ `stackedOn`) | la branche de la PR de cet amont |
| ≥ 2 en `inReview` | `bloquée` | — |
| au moins un en `ready` / `blocked` / `inProgress` | `bloquée` | — |
| label `attente-humain` posé | `attente-humain` | — |

Deux amonts non mergés, ça n'est plus une pile mais un graphe : il faudrait
fusionner deux branches vivantes, et chaque rebase de l'une casse l'autre.
Dis-le dans le récap plutôt que de bricoler.

`attente-humain` = la tâche attend Grégoire, pas une dépendance (§6). Elle
n'est pas prenable tant qu'il n'a pas répondu — sa réponse s'enregistre par
`board.sh comment <id> --human -m "…"`, ce qui **retire le label**, et le
verdict retombe tout seul. C'est aussi lisible depuis GitHub : le label est
visible dans la liste des issues, et l'humain peut y répondre en commentaire.

Cas particuliers avant de déclarer prenable :
- candidate `blocked` mais `prenable` au calcul → **débloque-la** au moment du
  claim (`board.sh claim` le fait), pas avant : la projection rattrape le
  calcul.
- candidate `ready` mais `bloquée` au calcul → `board.sh status <id> blocked
  -m "<raison du queue>"`. Une écriture, qui rend le tableau lisible pour
  l'humain sur GitHub.

Trouve la branche d'un amont en revue via `scripts/pr-state.sh --task <amont>`
→ `headRefName` (pas via le nom reconstruit : il peut avoir été renommé).

### Qui passe en premier — et quand demander

Ordre : `priority` d'abord, puis **enfant de stack** (il exploite du travail
déjà en revue et raccourcit la chaîne), puis numéro d'issue.

| Situation | Comportement |
|---|---|
| tâche passée en argument | tu la prends, sans question (après avoir vérifié son verdict — sinon tu dis pourquoi et tu t'arrêtes) |
| une seule prenable | tu la prends, en l'annonçant |
| une tête nette (priorité strictement supérieure, ou seul enfant de stack) | tu la prends, en disant **pourquoi** |
| plusieurs à égalité (même priorité, aucun avantage de stack) | **tu demandes** : liste courte (id, titre, epic, position dans le stack), et tu attends |
| `--drain` | jamais de question — l'ordre tranche, y compris les égalités |

Une égalité départagée par le seul numéro d'issue est un tirage au sort
déguisé : ne le présente pas comme un choix motivé.

Refuse et explique si : tâche déjà `inProgress` pour quelqu'un d'autre,
périmètre listé dans « Hors scope » de `CLAUDE.md`, ticket non-code que
personne ne peut faire à ta place (les `D-*` sont souvent des décisions
humaines, pas du travail d'agent : `D-4` demande une signature, `D-5` un
contrat — signale-le au lieu d'ouvrir une PR vide). Une description maigre
n'est pas un motif de refus : c'est le cadrage (§6) qui le dira.

## 5. Claim

Dans cet ordre — c'est le verrou :

1. `board.sh claim <id>` — assigne l'issue, pose `status:inProgress`, écrit
   l'entrée `pickup` du fil, et **refuse** si la tâche n'est pas `ready`/
   `blocked` (une reprise assumée : `--resume`).
2. `board.sh comment <id> -m "🤖 pickup — base <base>, session <url>"`
   (pas encore de branche : elle vient après le cadrage).
3. **Relis** : `claim` relit frais et te dit lui-même si le claim n'est pas
   confirmé (statut ou assignee inattendus). Un claim non confirmé, c'est une
   autre session (ou un reste de run précédent) — abandonne cette tâche et
   prends la suivante.

## 6. Cadrer — `refine-task`

Invoque le skill `refine-task` sur la tâche (tool `Skill`, `args:
"<id> --no-human"` en `--drain` ou en session autonome ; sans `--no-human` si
l'utilisateur est là — il répondra lui-même aux questions escaladées). Le dev
sceptique relit le ticket contre le code et `.context`, fait trancher le PM et
le tech lead, et écrit le cadrage dans le fil de l'issue.

| Verdict de refine-task | Ce que tu fais |
|---|---|
| `figé` | tu continues (§7) ; le cadrage est ton contrat, pas le ticket brut |
| `en attente humain` | `board.sh status <id> blocked -m "cadrage en attente"` (la tâche reste assignée ; le label `attente-humain` a été posé par refine), **pas de branche**. Récap : les questions, telles quelles. En `--drain` : tâche suivante. Sinon : stop. |
| `à redécouper` / `hors scope` | `board.sh status <id> ready -m "<verdict>"` (ce qui désassigne), le fil porte déjà le motif écrit par refine. Stop (ou suivante en `--drain`). Tu ne crées ni ne découpes rien, et tu ne touches pas à `backlog.md`. |

Quand Grégoire aura répondu — en commentaire sur l'issue, ou en session — c'est
**toi** qui l'enregistres par `board.sh comment <id> --human -m "…"` : c'est
cette commande qui retire le label `attente-humain` et fait retomber le
verdict. Un commentaire écrit à la main sur GitHub ne le retire pas ; si tu en
trouves un, réponds-lui par un `--human` qui le cite.

`--skip-refine` : uniquement sur demande explicite de l'utilisateur, jamais en
`--drain`, et le récap le dit.

## 7. Le worktree de la tâche, sa branche, ses commits

Le code d'une tâche ne s'écrit **jamais** dans le checkout principal. Chaque
tâche prise reçoit son propre `git worktree` : son index, son HEAD, son
`node_modules`. C'est ce qui permet à deux agents de travailler sur la même
machine sans que le `git switch` de l'un fasse disparaître le travail de
l'autre sous ses pieds.

```bash
git fetch origin
WT=$(scripts/worktree.sh create <id> --branch <prefix>/<id>-<slug> --base <base>)
scripts/board.sh branch <id> <prefix>/<id>-<slug>
cd "$WT"   # tout le travail de code se passe ici, et nulle part ailleurs
```

`create` écrit **le chemin sur stdout, le récit sur stderr** : `WT=$(…)` te
donne donc directement la racine de travail. Au passage il crée la branche
(`git worktree add -b`, base `origin/main` ou `origin/<branche-amont>`),
recopie les fichiers ignorés listés dans `worktree.copy` (`.env` & co, absents
d'un checkout neuf), puis lance `worktree.postCreate` (`pnpm install`). Compte
quelques dizaines de secondes : c'est le prix de la tranquillité, et il n'est
payé qu'une fois par tâche — d'où le fait qu'on le paie **après** le cadrage,
pas avant.

Ensuite, **toute** commande qui touche au code — édition, `pnpm test`,
`git add`, `git commit`, `git push` — porte sur `$WT`. Les scripts, eux,
marchent depuis n'importe quel répertoire courant : ils se replacent seuls sur
la racine du checkout qui les porte, et le cache du tableau est partagé par
tous les checkouts (une écriture de l'un invalide la lecture des autres).

Continue à les appeler par leur chemin dans le **checkout principal**, pas par
la copie qui se trouve dans le worktree : cette copie est celle de la branche,
donc potentiellement plus ancienne, et `sync` / `doctor` y liraient le
`backlog.md` de la branche au lieu de celui de `main`.

Worktree déjà là avec la bonne branche → c'est une reprise, `create` te le rend
tel quel. Déjà là avec une **autre** branche, ou branche déjà sortie ailleurs →
`create` refuse et te dit qui occupe la place : n'insiste pas, c'est presque
toujours un autre agent (`worktree.sh list`).

`worktree.enabled: false` ramène au comportement d'avant — `create` imprime
alors la racine principale et n'isole rien. À ne faire que sur demande.

`prefix` : `branch.prefix` mappé sur la nature du ticket (`FR-*` → `feat`,
`OPS-*` → `chore`…), `branch.default` sinon. L'id est **obligatoire** dans le
nom (§1 ter), tel quel, casse comprise. Slug : minuscules, ASCII, tirets,
~50 caractères. Branche homonyme déjà là (locale ou distante) → c'est une
reprise, reprends-la.

**Premier commit = impacts `.context` du cadrage**, s'il y en a (entrée dans
`01-decisions.md`, event au catalogue, port dans `50-ports.ts`…). Le design
bouge avant le code, dans la même PR, comme l'exige `CLAUDE.md`.

Le travail suit `CLAUDE.md` et le cadrage : **tranche verticale**, la DoD du
projet (E2E vert sur certification fictive, chaîne d'events avec
`correlation_id`) en plus de ce que dit le ticket. **TDD de la tranche
(D-10)** : après le commit `.context` s'il y en a, pour chaque comportement,
test rouge (le plus extérieur encore branchable) → min code → refactor.
Interdit d'écrire d'abord la suite de tests d'une couche. Un ticket FR
s'implémente dans `apps/web|backoffice/src/features/<capacité>/`, jamais dans
un `src/components|hooks|pages` racine (`10-monorepo-structure.md` §7). Un
défaut de design découvert *pendant* l'implémentation et que le cadrage n'a pas
vu : corrige `.context` **et** `01-decisions.md`, même commit, et dis-le dans
la PR — pas de réunion bis, sauf si ça remet en cause une décision du cadrage
(alors `refine-task` à nouveau, sur ce point seulement).

Commits conventionnels, corps en français, **trailer `Backlog:` sur chaque
commit**, plus les trailers imposés par le harness (`Co-Authored-By`,
`Claude-Session`) :

```
feat(api): upload de preuve avec conversion différée

Ferme la boucle HTTP → outbox → worker → DB pour la tranche T1.

Backlog: T1-2
Co-Authored-By: <trailer imposé par le harness>
Claude-Session: <url de session>
```

N'écris **pas** `Closes #N` dans un message de commit : le mot-clé appartient
au corps de la PR (§8), où il reste modifiable et où il ne se duplique pas à
chaque commit.

Échec ou hors de portée : **repasse la tâche en `ready`**, écris un `comment`
qui dit précisément ce qui bloque, pousse la branche pour ne rien perdre,
arrête-toi. Jamais de tâche abandonnée en `inProgress`.

## 7 bis. Ce que le worktree n'isole pas

Un worktree isole **le répertoire de travail**, pas le reste. Trois partages
subsistent, et ils comptent :

| Partagé | Conséquence |
|---|---|
| les refs et les objets git (un seul `.git`) | une branche ne peut être checkout que dans **un** worktree à la fois — c'est une protection, pas une gêne ; `git push` reste global |
| le tableau GitHub | deux agents peuvent viser la même tâche : le verrou est le **claim** (§5), pas le système de fichiers |
| l'infra docker (`pnpm dev:infra`) | mêmes ports, **même base Postgres, même Redis** pour tous les checkouts |

Le dernier point est le vrai piège : deux E2E lancés en parallèle depuis deux
worktrees écrivent dans **la même base**. Ne lance pas `pnpm dev:infra` depuis
un worktree si les conteneurs tournent déjà (les ports sont fixes, le second
échouerait), et si un autre worktree est visiblement au travail (`worktree.sh
list` le dit), signale-le plutôt que de faire tourner la suite E2E en même
temps que lui.

## 8. PR et handoff

```bash
git -C "$WT" push -u origin <branche>
gh pr create --base <base> --title "<id> · <titre>" --body-file <fichier>
```

`--base` = `main`, **ou la branche de l'amont si la PR est empilée**. Le corps :

1. première ligne `Closes #<n>` (le numéro vient de `board.sh num <id>`) —
   sur une PR empilée, écris-la quand même : elle deviendra active dès que le
   restack aura ramené la base sur `main` ;
2. **Cadrage** : le flux en une phrase, les décisions prises (Q → décision →
   qui), les hypothèses assumées — copié du fil de cadrage, pas reformulé ;
3. ce que fait la tranche, comment la vérifier (commandes exactes), la DoD
   cochée, le test qui est passé de rouge à vert (D-10) ;
4. pour une PR empilée, le bandeau :

```
> ⛓️ PR empilée sur #<n> (<tâche amont>). À merger après elle ;
> la base redescendra sur `main` automatiquement au restack.
```

Termine par le footer imposé (`🤖 Generated with [Claude Code]…` + lien de
session).

Puis dans le tableau :

```bash
scripts/board.sh pr <id> <url>
scripts/board.sh status <id> inReview -m "PR #<n>"
```

**Ne saute pas le `pr`** : c'est l'entrée de fil que relit la réconciliation du
prochain run, et le filet quand le nom de branche ou le titre a été modifié à
la main.

Puis rends la place — le worktree a fini son office :

```bash
scripts/worktree.sh remove <id>
```

Il **refuse** tant qu'il reste des modifications non commitées ou des commits
non poussés. Ce refus n'est pas un obstacle à contourner : il dit que la PR ne
contient pas tout ton travail. Regarde avant de `--force`, et ne force jamais
sur un worktree qui n'est pas le tien. `worktree.removeAfterPr: false` garde le
worktree en place — utile pour enchaîner les corrections de revue au même
endroit ; `worktree.sh doctor` liste alors ceux dont la PR est mergée et qui ne
servent plus à rien.

Et stop. Pas de merge. Les tâches qui dépendent de celle-ci viennent de devenir
prenables : c'est le déclencheur de la file, et il est implicite — le prochain
`/pickup-task` les verra par le calcul du §4.

## 9. Mode `--drain`

Réconcilier → prendre → cadrer → PR → recommencer, tant qu'il reste des
prenables. Garde-fous non négociables :

- **une seule tâche en vol** à la fois ; les branches s'enchaînent, et chaque
  tâche a son propre worktree, créé au §7 et rendu au §8 — un drain de trois
  tâches ne doit pas laisser trois checkouts complets derrière lui ;
- la PR empilée part de `origin/<branche-amont>`, pas du worktree de l'amont :
  c'est pour ça qu'on peut rendre celui-ci dès que sa branche est poussée ;
- `refine-task` en `--no-human` : ce qui remonte à l'humain met la tâche
  en `blocked` avec les questions, et on passe à la suivante — le drain ne
  s'arrête pas sur une question, il s'arrête sur une **erreur** ;
- arrêt immédiat à la première tâche en échec, au premier préflight rouge ;
- borne : `drain.maxTasksPerSession` (3), sauf consigne explicite ;
- récap après chaque tâche, pour que l'utilisateur puisse couper.

Le stack qui se forme est réel : 3 tâches drainées à la chaîne = 3 PR empilées
à relire dans l'ordre. Au-delà de 3–4 niveaux, chaque merge déclenche un
restack de toute la pile — dis-le au lieu d'empiler en silence.

Pour une file qui se vide au fil des merges :
`/loop 30m /pickup-task --reconcile`. La réconciliation seule est sûre à
répéter ; la prise de tâche ne l'est pas.

## Récap de fin (toujours)

```
Réconcilié : T0-1 (PR #14 mergée → #12 fermée) ; restack : PR #15 → main
Pris       : T0-2 (#13) — "Règle des dépendances lintée"  [tête de file, enfant de stack de T0-1]
Cadrage    : figé — 3 questions (1 produit, 2 archi), 1 tour · impacts .context : 01-decisions.md
Worktree   : .claude/worktrees/T0-2 (créé, pnpm install 38 s → rendu après la PR)
Branche    : feat/T0-2-lint-boundaries (base: origin/main, 4 commits)
PR         : https://github.com/…/pull/15 → inReview (Closes #13)
File       : 2 prenables · 1 en attente humaine (T0-3 : 2 questions) · 12 bloquées
Quota      : 4 812/5 000 lectures restantes cette heure
```
