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
