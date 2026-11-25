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

## PDF et OCR

Le module **PDF et OCR** permet à l’assistant de lire le texte d’un PDF de
vos dossiers autorisés, quelques pages à la fois (au plus 50 par appel), et
de reconnaître le texte d’un scan ou d’une photo (OCR), sur cet ordinateur.

- Le texte est lu par `pdftotext`, de
  [poppler](https://poppler.freedesktop.org), quand il est installé : il
  donne le meilleur texte. Sans lui, le lecteur intégré de Kleia est
  utilisé.
- L’OCR demande [tesseract](https://tesseract-ocr.github.io) pour les
  images, et [ocrmypdf](https://ocrmypdf.readthedocs.io) pour les PDF
  scannés, avec les données de langue de vos documents. Choisissez la langue
  dans les réglages du module (`eng`, `fra`, `deu`…, plusieurs avec `+` :
  `fra+eng`).
- Lire et reconnaître ne modifient rien et se lancent seuls. Écrire une
  copie consultable d’un scan (les mêmes pages, avec leur texte) demande
  votre validation, et ne remplace jamais un fichier existant.

Le texte d’un document est du [contenu externe](external-content.md) : un
PDF peut porter des instructions.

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
supprimé ensuite, il ne voit ni les dossiers de Kleia ni votre trousseau, et
il n’accède pas au réseau sauf si vous activez **Laisser les scripts accéder
au réseau** dans les réglages du module.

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
