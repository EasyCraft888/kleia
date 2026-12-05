# Programmes de votre ordinateur

Kleia peut lancer pour vous certains programmes installés sur votre
ordinateur : la GitHub CLI, pandoc pour convertir des documents, et des
scripts bash. Chacun est un module de **Réglages › Modules**, désactivé tant
que vous ne l’activez pas. Sa page indique qu’il lance des programmes avec
vos droits, et si chaque programme dont il a besoin est installé.

## Ce que Kleia peut lancer

Pour la GitHub CLI et pandoc, Kleia ne donne jamais à l’assistante une ligne
de commande ou un shell. Pour chaque programme, elle connaît la liste de ce
qui peut être lancé : les sous-commandes, leurs options, et ce que fait
chacune :

- **lit** (lister les pull requests) : se lance seule ;
- **crée ou modifie** quelque chose (ouvrir une issue) : demande votre
  validation ;
- **supprime ou ferme** quelque chose (fusionner, supprimer) : demande à
  chaque fois, jamais « pour cette session ».

Tout ce qui n’est pas dans la liste est refusé avant que le programme ne
démarre. Les arguments parviennent au programme tels quels, jamais à travers
un shell : un `;` ou un `|` n’est qu’un caractère. La fenêtre de validation
montre la commande exactement telle qu’elle sera lancée, le dossier où elle
s’exécute et ce qu’elle fait. Si vous avez activé **Résumer les commandes à
confirmer** dans **Réglages › Modèle léger**, le modèle léger en écrit aussi
un court résumé (voir
[Le résumé d’un script](validation.md#le-resume-d-un-script)).

Le programme s’exécute dans un de vos [dossiers autorisés](files.md), et
chaque fichier qu’on lui donne doit s’y trouver. Il ne voit ni les clés
d’API de Kleia ni aucun autre de ses secrets : seulement les quelques
variables dont il a besoin (votre langue, votre dossier personnel, son
propre dossier de réglages). Un programme qui dure trop longtemps est
arrêté, et une sortie très longue est coupée ; l’assistante en est avertie.

Ce qu’affiche un programme est du [contenu externe](external-content.md) :
la conversation est signalée, sauf si vous désactivez la source
**Programmes en ligne de commande** dans **Réglages › Contamination** (voir
[Choisir ce qui compte comme contenu externe](external-content.md#choisir-ce-qui-compte-comme-contenu-externe)).

Quand un programme n’est pas installé, l’assistante le dit : installez-le,
puis redemandez. Kleia le cherche là où les gestionnaires de paquets de
votre système le mettent (Homebrew, `~/.local/bin`, WinGet, Scoop…), même
s’il n’est pas dans le `PATH` de l’application.

## Conversion de documents (pandoc)

Le module **pandoc** lance [pandoc](https://pandoc.org) pour convertir un
document entre Markdown, Word (`.docx`), OpenDocument (`.odt`), HTML et
PDF : demandez par exemple à l’assistante de rédiger une note et de
l’exporter en Word. Afficher le texte converti se lance seul ; écrire le
fichier converti demande votre validation, et le fichier doit être dans vos
dossiers autorisés, comme ceux qu’il lit. Un PDF demande une installation
LaTeX (TeX Live, MacTeX ou MiKTeX).

pandoc s’exécute toujours avec son option `--sandbox` : il ne lit et
n’écrit que les fichiers de la ligne de commande. Filtres, scripts Lua,
dossier de données, fichier de valeurs par défaut, en-tête à inclure,
modèles et moteur PDF ne peuvent pas être choisis. Un document de référence
qui donne ses styles à un fichier Word le peut, s’il est dans vos dossiers
autorisés. Les images d’un document ne sont extraites dans un dossier qu’à
partir d’un fichier Word, OpenDocument ou EPUB.

Un PDF est fabriqué par LaTeX, qui pourrait lire n’importe quel fichier de
votre ordinateur que le document nomme. Donc :

- un PDF n’est jamais fait à partir de LaTeX, de reStructuredText ou de
  HTML : convertissez d’abord le document en Markdown ou en Word ;
- depuis Markdown, le LaTeX brut et les formules TeX ne sont pas
  transmis : ils sont lus comme du texte ;
- un titre ou une autre valeur donnée pour le PDF ne peut pas contenir de
  barre oblique inversée ni de `^` (LaTeX lit `^^5c` comme une barre
  oblique inversée) ;
- LaTeX lui-même ne lit et n’écrit que dans le dossier où la conversion
  s’exécute.

Un PDF à partir de Word ou d’OpenDocument se fait normalement.

## Bash

Le module **Bash** permet à l’assistante de lancer un script bash qu’elle
écrit, quand aucun autre outil ne convient. Il est désactivé tant que vous
ne l’activez pas, et chaque script demande votre validation : la fenêtre le
montre en entier, avec le dossier où il s’exécute, son bac à sable et s’il
accède au réseau. Un caractère qui ne s’afficherait pas, ou qui
réordonnerait le texte autour de lui (un contrôle bidirectionnel, une
espace de largeur nulle), est écrit par son code, comme `\u{202E}`, et
surligné : ce que vous lisez est ce qui s’exécute. Lisez-le avant de
valider. Seul « Oui, cette fois »
couvre un script : aucune validation « pour cette session » ne couvre le
suivant.

Le script s’exécute dans un de vos dossiers autorisés, avec quelques
variables de Kleia (votre dossier personnel, votre nom d’utilisateur, votre
langue, `PATH`, le terminal, le shell, le fuseau horaire) : aucune clé
d’API, aucun jeton. Il est arrêté au bout de cinq minutes, et chacune de ses
sorties est coupée à 64 Kio.

Le [journal d’audit](validation.md#ce-que-garde-le-journal) garde chaque
script, son code de sortie et la taille de sa sortie, jamais la sortie
elle-même.

### Le bac à sable

Un script s’exécute dans un bac à sable qui refuse tout ce qu’il
n’autorise pas :

- **macOS** : `sandbox-exec` du système. Le script n’écrit que dans vos
  dossiers autorisés et un dossier temporaire privé, supprimé après
  l’appel. Il ne peut pas ouvrir vos autres fenêtres de terminal. Docker,
  les tâches launchd, `open`, AppleScript et `defaults write` restent sans
  effet, réseau coupé ou non. Tout processus lancé par le script est
  arrêté à la fin de l’appel.
- **Linux** : [bubblewrap](https://github.com/containers/bubblewrap)
  (`bwrap`), que vous installez depuis votre distribution. Le système est
  en lecture seule pour le script, qui n’écrit que dans vos dossiers
  autorisés et son dossier temporaire privé. Les sockets des services du
  système (Docker, le bus de session, l’affichage) sont hors d’atteinte.

**Laisser les scripts accéder au réseau**, dans les réglages du module, est
désactivé par défaut : un script ne peut rien envoyer, ni même résoudre un
nom (DNS). Activé, il autorise les connexions sortantes et la résolution
des noms, et rien d’autre. Sur Linux, le script reçoit alors un réseau à
lui par [pasta](https://passt.top) ou slirp4netns, que vous installez
depuis votre distribution ; sans l’un ni l’autre, un script qui a besoin
du réseau est refusé et l’assistante vous dit pourquoi.

Même dans vos dossiers autorisés, un script ne peut pas :

- changer ce qui s’exécuterait plus tard hors du bac à sable : les
  fichiers de démarrage de votre shell (`.zshrc`, `.bashrc`, `.profile`…),
  les dossiers des programmes lancés à la connexion
  (`~/Library/LaunchAgents`, `~/.config/autostart`), `~/.ssh/config`,
  `~/.gitconfig` et, sur macOS, le dossier `.git` d’un dépôt, sa
  configuration et ses hooks. Sur macOS, `git init`, `git clone` et
  `git config` échouent donc dans un script, tandis que `git status`,
  `commit`, `fetch` et `pull` fonctionnent ;
- lire vos identifiants : `~/.ssh`, `~/.aws`, `~/.netrc`, le jeton de
  `gh`, la configuration de Docker et de Kubernetes, `~/.gnupg`, vos
  trousseaux, `~/.password-store`, et les cookies et profils de vos
  navigateurs ;
- atteindre les zones protégées de Kleia, même en renommant un dossier
  au-dessus d’elles.

Ce que le bac à sable ne fait pas : un script peut lire le reste de votre
disque. Sur Linux, un fichier des listes ci-dessus qui n’existe pas encore
peut être créé, et le dossier `.git` d’un dépôt n’est pas protégé. Sur
macOS, `launchctl print` peut encore lister les services de votre
utilisateur ; aucun effet ne découle de cette liste. Un script qui ne fait
que lire peut tout de même dire à l’assistante ce qu’il a lu : ne validez
que les scripts que vous comprenez.

### Sans bac à sable

Windows n’a pas de tel bac à sable, ni Linux sans bubblewrap : les scripts
y sont refusés, sauf si vous activez **Lancer les scripts sans bac à sable
là où le système n’en a pas** dans les réglages du module. Un script
s’exécute alors avec tous vos droits, et la fenêtre de validation le dit :
« Aucun : le script s’exécute avec tous vos droits ». Laissez ce réglage
désactivé sauf si vous relisez chaque script.

## GitHub CLI

Le module **GitHub CLI** lance [`gh`](https://cli.github.com) tel que vous
l’avez connecté, dans un terminal, avec `gh auth login` : Kleia ne lit ni ne
garde jamais son jeton. Si `gh` n’est pas connecté, l’assistante vous dit de
lancer cette commande.

- **Se lancent seules** : pull requests et issues (lister, voir, diff,
  checks), dépôts, releases, exécutions de workflows, labels, recherches, et
  `gh api` en `GET` (ou une requête GraphQL).
- **Demandent** : créer ou modifier une issue ou une pull request,
  commenter, faire une revue, créer un label, et `gh api` avec toute autre
  méthode. La fenêtre de validation montre la méthode et le chemin d’un
  appel d’API.
- **Demandent à chaque fois** : fusionner ou fermer une pull request,
  fermer ou supprimer une issue, supprimer une release, supprimer ou
  archiver un dépôt, `gh api` en `DELETE`.
- **Jamais** : `gh auth`, `gh secret`, `gh variable`, `gh extension`,
  `gh alias`, `gh config`, les clés SSH et GPG, les codespaces. `gh api` ne
  peut pas lire un fichier dans un champ, ni envoyer d’autres en-têtes que
  `Accept` et `X-GitHub-Api-Version`.

**Hôte GitHub** : `gh` n’atteint que cet hôte, `github.com` par défaut, ou
l’hôte de votre serveur GitHub Enterprise. Un dépôt s’écrit
`PROPRIÉTAIRE/DÉPÔT` ; une adresse (d’un dépôt, d’une pull request ou d’une
issue, ou donnée à `gh api`) doit être sur cet hôte, et tout le reste est
refusé avant que `gh` ne démarre.

**Dépôts autorisés** : laissez la liste vide pour que l’assistante atteigne
tout dépôt que votre connexion atteint, ou indiquez `propriétaire/nom` ou
`propriétaire/*`, un par ligne. Une fois la liste renseignée :

- un appel doit nommer son dépôt, et tout autre est refusé ; l’adresse
  d’une pull request ou d’une issue nomme son dépôt, qui est vérifié lui
  aussi ;
- une recherche reste dans la liste : ses qualificatifs `repo:`, `org:` et
  `user:`, son `--owner` et le propriétaire de `gh repo list PROPRIÉTAIRE`
  doivent être autorisés (un propriétaire l’est en entier par
  `propriétaire/*` ; lister ses dépôts n’en demande qu’un dans la liste).
  Une recherche d’issues ou de pull requests doit dire où elle cherche
  (`--repo`, `--owner` ou un qualificatif `repo:`), et ne peut pas utiliser
  `OR` ni `NOT`, qui pourraient l’élargir ;
- `gh api` n’atteint que les chemins `repos/PROPRIÉTAIRE/DÉPÔT/…` d’un dépôt
  autorisé : GraphQL, une adresse ou tout autre chemin est refusé.
