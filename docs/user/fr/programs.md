# Programmes de votre ordinateur

Kleia peut lancer pour vous certains programmes installés sur votre
ordinateur, comme la GitHub CLI. Chacun est un module de **Réglages ›
Modules**, désactivé tant que vous ne l’activez pas. Sa page indique qu’il
lance un programme avec vos droits, et si ce programme est installé.

## Ce que Kleia peut lancer

Kleia ne donne jamais à l’assistant une ligne de commande ou un shell. Pour
chaque programme, elle connaît la liste de ce qui peut être lancé : les
sous-commandes, leurs options, et ce que fait chacune :

- **lit** (lister les pull requests) : se lance seule ;
- **crée ou modifie** quelque chose (ouvrir une issue) : demande votre
  validation ;
- **supprime ou ferme** quelque chose (fusionner, supprimer) : demande à
  chaque fois, jamais « pour cette session ».

Tout ce qui n’est pas dans la liste est refusé avant que le programme ne
démarre. La fenêtre de validation montre la commande exactement telle
qu’elle sera lancée, le dossier où elle s’exécute et ce qu’elle fait.

Le programme s’exécute dans un de vos [dossiers autorisés](files.md), et
chaque fichier qu’on lui donne doit s’y trouver. Il ne voit ni les clés
d’API de Kleia ni aucun autre de ses secrets : seulement les quelques
réglages dont il a besoin (votre langue, votre dossier personnel). Ce qu’il
affiche est du [contenu externe](external-content.md) : la conversation est
signalée, sauf si vous désactivez la source « Programmes en ligne de
commande ».

Quand un programme n’est pas installé, l’assistant le dit : installez-le,
puis redemandez. Kleia le cherche là où les gestionnaires de paquets de
votre système le mettent (Homebrew, `~/.local/bin`, WinGet…), même s’il
n’est pas dans le `PATH` de l’application.

## Conversion de documents (pandoc)

Le module **Conversion de documents** lance [pandoc](https://pandoc.org) pour
convertir un document entre Markdown, Word (`.docx`), OpenDocument
(`.odt`), HTML et PDF : demandez par exemple à l’assistant de rédiger une
note et de l’exporter en Word. Afficher le texte converti se lance seul ;
écrire le fichier converti demande votre validation, et le fichier doit être
dans vos dossiers autorisés, comme ceux qu’il lit. Un PDF demande une
installation LaTeX (TeX Live, MacTeX ou MiKTeX).

pandoc s’exécute toujours avec son option `--sandbox`. Filtres, scripts
Lua, dossier de données, fichier de valeurs par défaut, modèles et moteur
PDF ne peuvent pas être choisis. Pour un PDF, le LaTeX brut du Markdown est
ignoré, car il pourrait lire n’importe quel fichier de votre ordinateur.

## Requêtes sur les données (DuckDB)

Le module **Requêtes sur les données** lance [DuckDB](https://duckdb.org)
pour que l’assistant calcule sur tout un tableur ou fichier de données, au
lieu d’en lire les premières lignes : demandez-lui par exemple « le total de
la colonne montant par mois dans ce tableur ». Il lit les fichiers CSV,
Parquet, JSON et Excel (`.xlsx`) de vos [dossiers autorisés](files.md).

Une requête ne fait que lire : elle se lance seule. L’assistant nomme chaque
fichier qu’il lit, et DuckDB n’en lit aucun autre : ni un autre fichier du
dossier, ni rien hors de vos dossiers autorisés ou dans les dossiers de
Kleia, ni rien sur le réseau. Kleia lance DuckDB sans fichier de base de
données et le verrouille avant la requête : un seul `SELECT`, et rien qui
écrive un fichier, ouvre une base, change un réglage ou installe ou charge
une extension. Pour exporter un résultat dans un fichier, demandez-le par un
autre outil (un fichier écrit, pandoc, ou un script [Bash](#bash) que vous
validez). Le résultat revient en CSV ; au-delà de 64 Kio il est coupé, et
l’assistant en est averti.

Kleia a besoin de DuckDB **1.4.1 ou plus récent** ; une version plus
ancienne est refusée, avec son numéro. Les fichiers Excel demandent
l’extension `excel` de DuckDB, que Kleia n’installe jamais lui-même.
Installez-la une fois, dans un terminal :

```sh
duckdb -c "INSTALL excel"
```

## Bash

Le module **Bash** permet à l’assistant de lancer un script bash qu’il
écrit, quand aucun autre outil ne convient. Chaque script demande votre
validation, et la fenêtre le montre en entier, avec le dossier où il
s’exécute : lisez-le avant de valider. Aucune validation « pour cette
session » ne couvre le script suivant.

Un script s’exécute dans un bac à sable : sur macOS, `sandbox-exec` du
système ; sur Linux, [bubblewrap](https://github.com/containers/bubblewrap)
(`bwrap`), que vous installez depuis votre distribution. Dans le bac à sable,
il ne peut écrire que dans vos dossiers autorisés et un dossier temporaire
supprimé ensuite, il ne voit ni les dossiers de Kleia, ni votre trousseau, ni
votre dossier SSH (`~/.ssh` ; sur macOS, ni vos identifiants git non plus),
et il n’accède pas au réseau sauf si vous activez **Laisser les scripts
accéder au réseau** dans les réglages du module. Un script ne peut donc pas
utiliser git par SSH : vos clés restent hors de sa portée.

Windows n’a pas de tel bac à sable : les scripts y sont refusés, sauf si
vous activez **Lancer les scripts sans bac à sable**. Un script s’exécute
alors avec tous vos droits, et la fenêtre de validation le dit.

Le journal des actions garde chaque script, son code de sortie et la taille
de sa sortie.

## GitHub CLI

Le module **GitHub CLI** lance [`gh`](https://cli.github.com) tel que vous
l’avez connecté, dans un terminal, avec `gh auth login` : Kleia ne lit ni ne
garde jamais son jeton. Si `gh` n’est pas connecté, l’assistant vous dit de
lancer cette commande.

- **Se lancent seules** : pull requests et issues (lister, voir, diff,
  checks), dépôts, releases, exécutions de workflows, labels, recherches, et
  `gh api` en `GET`.
- **Demandent** : créer ou modifier une issue ou une pull request,
  commenter, faire une revue, créer un label, et `gh api` avec toute autre
  méthode. La fenêtre de validation montre la méthode et le chemin d’un
  appel d’API.
- **Demandent à chaque fois** : fusionner ou fermer une pull request,
  fermer ou supprimer une issue, supprimer une release, supprimer ou
  archiver un dépôt, `gh api` en `DELETE`.
- **Jamais** : `gh auth`, `gh secret`, `gh extension`, `gh alias`,
  `gh config`, les clés SSH et GPG, les codespaces. `gh api` ne peut pas
  joindre une autre adresse que l’API de GitHub, lire un fichier dans un
  champ, ni envoyer d’autres en-têtes que `Accept` et
  `X-GitHub-Api-Version`.

**Dépôts autorisés** : laissez la liste vide pour que l’assistant atteigne
tout dépôt que votre connexion atteint, ou indiquez `propriétaire/nom` ou
`propriétaire/*`. Une fois la liste renseignée, chaque appel doit nommer son
dépôt, et tout autre est refusé.

## Git

Le module **Git** lance [`git`](https://git-scm.com) sur un dépôt de vos
[dossiers autorisés](files.md), avec vos propres réglages git (votre nom,
vos clés SSH, votre gestionnaire d’identifiants).

- **Se lance seul** : l’état (`status`), l’historique (`log`), les
  différences (`diff`, `show`), `blame`, la liste des branches, et ce que
  `clean -n` supprimerait.
- **Demande** : ajouter des fichiers, valider un commit (toujours avec un
  message : aucun éditeur ne s’ouvre), passer sur une branche, créer une
  branche, supprimer une branche fusionnée, et un `reset` qui garde vos
  modifications.
- **Demande à chaque fois** : pousser (`push`), `reset --hard`,
  `clean -f`, et ce qui jette du travail : restaurer des fichiers avec
  `checkout`, forcer un `checkout`, supprimer une branche non fusionnée,
  modifier le dernier commit (`--amend`).
- **Jamais** : `rebase`, `fetch`, `pull`, `stash`, `switch`, `restore`,
  `tag`, `merge`, `clone`, `remote`, vos alias, les options globales de
  git, une forme interactive ou `--patch`, et un push forcé.

**Les hooks ne se lancent jamais** : ni ceux du dépôt ni les vôtres, quoi
que disent ses réglages. Vos vérifications avant commit se lancent quand
vous validez dans un terminal.

**Le dépôt doit être dans vos dossiers autorisés** : sa copie de travail,
son dossier git, le dépôt que partage une copie de travail liée et les
objets qu’il emprunte. Un dossier situé dans un dossier autorisé mais dont
le dépôt est au-dessus est refusé, de même qu’un dépôt dont le dossier git
contient un lien symbolique (ou, sous Windows, une jonction) : git le
suivrait hors du dossier. Il en va de même d’un dépôt dont le dossier git
contient autre chose que des dossiers et des fichiers ordinaires (un tube
nommé, par exemple). Avant que vos dossiers autorisés aient été vérifiés,
Kleia ne lit rien du dépôt que le fichier `.git` de sa copie de travail.

**Un dépôt dont l’index nomme un chemin hors de lui est refusé** : git se
fie à la liste des fichiers de son index (`.git/index`), donc un index qui
nomme `../../secret.txt`, un chemin absolu ou un fichier du dossier `.git`
ferait afficher ou écraser ce fichier par git. Kleia lit l’index d’abord
et refuse, avec le chemin, celui qui nomme un chemin hors de la copie de
travail ou dans son dossier git, ou qu’il ne sait pas lire. Les index que
git écrit lui-même passent.

**Un dépôt dont la configuration propre contient autre chose que l’habituel
est refusé** : le `.git/config` d’un dépôt est écrit par qui l’a créé, donc
Kleia n’y lance git que s’il contient ce qu’écrivent `git init` et
`git clone` : les réglages de format et de fichiers de `core`, les
extensions de format qu’écrit `git init`, l’adresse et les règles de
récupération de ses dépôts distants (qui ne récupèrent que dans les
`refs/remotes/<dépôt distant>/` de ce dépôt distant), le dépôt distant que
suit chaque branche, l’adresse de ses sous-modules, votre nom et votre
e-mail, `init.defaultBranch` et `pull.rebase`. Tout le reste (un alias, un
filtre comme celui de Git LFS, un programme de diff, un pager, un proxy, un
réglage de push, un `include`, un gestionnaire d’identifiants…) est refusé,
avec le nom du réglage. Déplacez un tel réglage dans votre configuration
globale (`git config --global`) si vous vous y fiez. Votre configuration
globale est prise telle quelle : le `.gitattributes` d’un dépôt peut
toujours choisir un filtre que vous y avez défini (celui de Git LFS, par
exemple), qui s’applique aux fichiers que le dépôt indique.

**Un push ne va que vers un dépôt distant que le dépôt déclare**
(`origin`, par exemple), jamais vers une adresse écrite par l’assistant, et
l’assistant doit le nommer : un push sans dépôt distant est refusé. La
fenêtre de validation montre le dépôt distant et l’adresse que le dépôt lui
donne ; votre propre réglage `url.….pushInsteadOf`, si vous en avez un,
peut encore la réécrire. Un push vérifie toujours le certificat du serveur.
Les signatures ne sont jamais vérifiées : aucun programme de signature ne
se lance (`%G?` dans un format de log affiche `N`).

**Git ne fait que lire un dépôt qui en contient un autre** : un dépôt avec
des sous-modules (un fichier `.gitmodules`), ou avec un autre dépôt dans sa
copie de travail (un dossier qui contient un `.git`, copie de travail liée
comprise). Ajouter, valider, pousser et toute autre modification y sont
refusés, car git lancerait ce que dit la configuration propre de cet autre
dépôt ; la lecture fonctionne toujours, et la modification d’un sous-module
s’affiche comme son commit. Une copie de travail trop grande pour être
vérifiée (plus de 200 000 fichiers et dossiers) est refusée pour les
modifications aussi.

Ce qu’affiche git, messages de commit et différences compris, est du
[contenu externe](external-content.md).

## Fichiers dans le cloud (rclone)

Le module **Fichiers dans le cloud (rclone)** lance
[rclone](https://rclone.org) sur vos remotes rclone : les stockages cloud
que vous avez configurés dans un terminal avec `rclone config` (Google
Drive, Dropbox, OneDrive, S3…). Kleia ne lit jamais la configuration de
rclone ni ses jetons, et ne lui passe aucun de vos réglages `RCLONE_*` : le
dossier de configuration de rclone (`~/.config/rclone`, `~/.rclone.conf`,
`$XDG_CONFIG_HOME/rclone`, `%APPDATA%\rclone` sous Windows, et le
`rclone.conf` placé à côté du programme rclone) fait partie de
[vos secrets](files.md#fichiers-et-dossiers-proteges), qu’aucun outil de
l’assistant ne lit ni ne modifie, même dans un dossier autorisé. Un
emplacement est soit `remote:chemin`, sur un de vos remotes, soit un
fichier ou un dossier de vos [dossiers autorisés](files.md), vérifié comme
tout autre.

- **Se lance seul** : lister un dossier (`ls`, `lsf`, `lsjson`, `lsd`), lire
  un fichier (`cat`), la taille d’un dossier, et la liste de vos remotes.
- **Demande** : copier avec `--ignore-existing` (un fichier déjà présent à
  la destination est laissé tel quel), dans tous les sens (depuis le cloud,
  vers le cloud, entre deux remotes), et créer un dossier. Un envoi fait
  sortir votre fichier de cet ordinateur : la fenêtre de validation nomme le
  remote.
- **Demande à chaque fois** : une copie sans `--ignore-existing`, qui
  remplace les fichiers différents (la fenêtre indique « overwrite »),
  `sync`, `move`, `moveto`, et les suppressions (`delete`, `deletefile`,
  `purge`, `rmdir`, `rmdirs`).
- **Jamais** : `rclone config`, `authorize`, `obscure`, `serve`, `mount`,
  `rcd`, `rc`, `backend`, `selfupdate`, les liens publics (`link`),
  `bisync`, `dedupe`, `cleanup`, `copyurl`, `rcat`, ni les options qui
  choisissent un autre fichier de configuration, un fichier de journal, une
  commande de mot de passe, les réglages propres à un backend, un dossier de
  sauvegarde ou des suppressions supplémentaires.

**Remotes autorisés** : indiquez les noms des remotes que l’assistant peut
atteindre, tels que `rclone listremotes` les affiche (sans le `:`). Une
liste vide n’en autorise aucun, contrairement à celle de GitHub CLI, où une
liste vide autorise tout dépôt.

**Seulement des remotes cloud** : à chaque appel, Kleia demande à rclone le
type de chaque remote nommé. Un remote de type `local` est un dossier de cet
ordinateur hors de vos dossiers autorisés, et un remote qui en enveloppe un
autre (`alias`, `union`, `combine`, `chunker`, `compress`, `hasher`,
`cache`) ou un système de fichiers réseau (`sftp`, `smb`, `webdav`, `ftp`,
`http`) peut en être un aussi : ils sont refusés, même listés. Les remotes
chiffrés (`crypt`) et une configuration rclone chiffrée ne sont pas pris en
charge. Un remote écrit dans l’appel lui-même (`:local:/etc`,
`gdrive,root_folder_id=x:`) est refusé.

**Destinations locales** : un dossier local où rclone écrirait, ou d’où il
déplacerait des fichiers, ne doit contenir aucun lien (lien symbolique,
jonction Windows) ni fichier spécial : rclone écrirait à travers le lien,
hors de ce que Kleia a vérifié. Un tel appel est refusé et nomme le lien ;
un dossier trop grand pour être vérifié (plus de 200 000 entrées) aussi.
rclone n’écrit jamais de dossier ou de fichier `.git` dans une destination
locale : l’assistant peut y écarter des fichiers (`--exclude`), mais pas en
choisir avec `--include` ou `--filter`, que rclone appliquerait avant la
règle qui écarte `.git`. Votre dossier personnel (ou un dossier qui contient
votre configuration du shell ou de git) n’est jamais une destination.

**rclone installé pendant que Kleia tourne** : Kleia protège le
`rclone.conf` placé à côté du programme rclone quand il trouve rclone au
démarrage. Si vous installez rclone, ou en rendez un autre accessible,
pendant que Kleia tourne, et qu’un `rclone.conf` se trouve à côté, chaque
appel à rclone est refusé jusqu’à ce que vous redémarriez Kleia.

Un fichier local dont le nom contient un `:` est lu comme un remote :
écrivez-le `./nom:avec-deux-points`. Ce qu’affiche rclone, noms de fichiers
compris, est du [contenu externe](external-content.md).
