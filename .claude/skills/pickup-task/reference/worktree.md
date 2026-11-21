# Le worktree d'une tâche

Lu au besoin depuis `SKILL.md` §7.

## Pourquoi

Le code d'une tâche ne s'écrit jamais dans le checkout principal. Chaque tâche
reçoit son `git worktree` : son index, son HEAD, ses dépendances installées. Deux agents
travaillent alors sur la même machine sans que le `git switch` de l'un fasse
disparaître le travail de l'autre.

Coût : le temps de `worktree.postCreate` (en général `.commands.install`), payé une fois par tâche —
d'où le fait qu'on le paie **après** le cadrage.

## Ce que fait `worktree.sh create`

Écrit **le chemin sur stdout, le récit sur stderr** (`WT=$(…)` donne donc la
racine). Crée la branche (`git worktree add -b`, base `origin/main` ou
`origin/<branche-amont>`), recopie les fichiers ignorés listés dans
`worktree.copy` (`.env` & co), puis lance `worktree.postCreate` (l'installation des dépendances).

- Worktree déjà là avec la **bonne** branche → reprise, rendu tel quel.
- Déjà là avec une **autre** branche, ou branche déjà sortie ailleurs → refuse
  et dit qui occupe la place. N'insiste pas (`worktree.sh list`).
- `worktree.enabled: false` → `create` imprime la racine principale et n'isole
  rien. Sur demande seulement.

## Appeler les scripts

Toute commande qui touche au code porte sur `$WT`. Les scripts, eux, marchent
depuis n'importe quel répertoire : ils se replacent seuls sur la racine du
checkout qui les porte.

Appelle-les par leur chemin dans le **checkout principal**, pas par la copie du
worktree : celle-ci est celle de la branche, donc potentiellement plus ancienne
— tu ferais tourner une version périmée du protocole.

## Nommage de branche

`prefix` = `branch.prefix` mappé sur la nature du ticket (`FR-*` → `feat`,
`OPS-*` → `chore`…), `branch.default` sinon. L'id est **obligatoire** dans le
nom, tel quel, casse comprise. Slug : minuscules, ASCII, tirets, ~50 caractères.
Branche homonyme déjà là (locale ou distante) → c'est une reprise.

## Rendre la place

`worktree.sh remove <id>` **refuse** tant qu'il reste des modifications non
commitées ou des commits non poussés. Ce refus dit que la PR ne contient pas
tout ton travail : regarde avant de `--force`, et ne force jamais sur un
worktree qui n'est pas le tien.

`worktree.removeAfterPr: false` le garde en place — utile pour enchaîner les
corrections de revue ; `worktree.sh doctor` liste alors ceux dont la PR est
mergée.

## Ce que le worktree n'isole pas

| Partagé | Conséquence |
|---|---|
| les refs et objets git (un seul `.git`) | une branche n'est checkout que dans **un** worktree à la fois ; `git push` reste global |
| le tableau GitHub | deux agents peuvent viser la même tâche : le verrou est le **claim**, pas le système de fichiers |
| toute ressource machine du dépôt (serveur de dev, conteneurs, base locale, dossiers de données de l'app) | mêmes ports, **mêmes données** |

Le dernier point mord dès que le dépôt en a : deux suites d'intégration ou
deux `.commands.dev` lancés en parallèle se disputent ports et données. Ne
relance pas une ressource qui tourne déjà, et si un autre worktree est au
travail (`worktree.sh list`), signale-le au lieu de lancer en même temps que lui.
