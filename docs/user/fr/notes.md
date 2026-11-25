# Notes

Demandez à l'assistante d'écrire, lire, modifier ou retrouver vos notes :
« prends une note : *demander au notaire pour l'acte* », « qu'ai-je écrit sur
le jardin ? », « ajoute *appeler le voisin* à ma note sur la maison »,
« liste mes dernières notes ». Une note a un titre et un corps écrit en
Markdown (titres, listes, gras…).

L'assistante peut créer une note, la lire, changer son titre, remplacer son
contenu ou ajouter un paragraphe à la fin, chercher dans vos notes (titres et
contenu, quelle que soit la casse), les lister, les plus récemment modifiées
d'abord, et les supprimer.

L'assistante travaille sur vos notes d'elle-même, sans demander votre
validation, sauf pour en supprimer une : une suppression est irréversible,
elle demande donc toujours d'abord. Vous pouvez changer ces règles dans la
[configuration](configuration.md#regles-de-validation). Après avoir lu du
contenu venu de l'extérieur (voir [Contenu externe](external-content.md)),
chaque modification demande d'abord votre validation.

## Le panneau des notes

Cliquez sur **Notes** dans la barre latérale pour ouvrir vos notes dans le
panneau latéral : chaque note avec la date de sa dernière modification, la plus
récente d'abord. Saisissez du texte dans le champ de recherche pour ne garder
que les notes dont le titre ou le texte contient ce que vous avez saisi,
quelle que soit la casse ; chaque résultat montre un extrait du texte.

Cliquez sur une note pour l'ouvrir ; **Nouvelle note** en démarre une vide.
**Toutes les notes** vous ramène à la liste.

## Modifier une note

Une note a un titre et un texte écrit en Markdown, affiché tel quel, dans une
police à chasse fixe. Passez à **Aperçu** pour le voir mis en forme (titres,
listes, gras, liens, code, formules, diagrammes…), puis revenez à
**Modifier** pour le changer. **Côte à côte** affiche le texte et son aperçu
ensemble : à côté quand le panneau est large, en dessous sinon. Faites
glisser la ligne qui les sépare pour les redimensionner ; l'aperçu suit le
défilement du texte. Les liens s'ouvrent dans votre navigateur ; les images
ne sont pas chargées. Voir [Lire les réponses et les documents](reading.md)
pour tout ce que l'aperçu met en forme.

Vos modifications ne sont enregistrées que lorsque vous cliquez sur
**Enregistrer** ou appuyez sur ⌘S (Ctrl+S) ; d'ici là, l'éditeur affiche
**Modifications non enregistrées**. Ce que vous enregistrez s'applique
immédiatement, sans l'assistante et sans validation, et l'assistante lit le
nouveau texte la prochaine fois qu'elle ouvre ou cherche dans vos notes.

Kleia n'abandonne jamais de modifications non enregistrées sans vous le
demander : revenir à la liste, ouvrir une autre note ou fermer le panneau
demande d'abord s'il faut les abandonner. Choisissez **Continuer la saisie**
pour rester sur la note.

**Supprimer**, en haut de l'éditeur, supprime définitivement la note et son
fichier, après votre confirmation, et vous ramène à la liste.

## Quand une note a changé entre-temps

Si l'assistante modifie la note que vous éditez avant que vous
enregistriez, Kleia n'écrase pas sa modification : l'enregistrement indique
que la note a changé depuis que vous l'avez ouverte, et votre texte reste dans
l'éditeur. Choisissez :

- **Recharger** pour voir la note telle qu'elle est maintenant, en abandonnant
  votre texte (Kleia vous demande d'abord de confirmer) ;
- **Continuer la saisie** pour garder votre texte, par exemple pour copier ce
  que vous voulez conserver avant de recharger.

Quand la note que vous avez ouverte change et que vous n'avez aucune
modification non enregistrée, l'éditeur affiche simplement la nouvelle
version.

## Dans la conversation

Quand l'assistante crée, lit ou modifie une note, sa réponse montre la note
sous forme de carte : son titre, la date de sa dernière modification et, pour
une note qu'elle a lue, le début de son texte.
Une liste ou une recherche de l'assistante montre les notes trouvées. Cliquez
sur **Ouvrir**, ou sur une note de la liste, pour l'ouvrir dans le panneau
latéral.

Le brouillon de travail de l'assistante n'est pas une note. Pour le garder
comme note, utilisez **Enregistrer comme note** sous son bloc (voir
[Le brouillon de travail](interface.md#le-brouillon-de-travail)).

Le panneau suit chaque modification, la vôtre ou celle de l'assistante, ainsi
que vos modifications des fichiers de notes quand vous revenez dans Kleia.

## Transcrire une réunion

Demandez à l’assistant de transcrire un enregistrement de vos dossiers
autorisés, un fichier audio ou vidéo (« transcris reunion.m4a et
résume-la »). Il est transcrit sur cet ordinateur, rien n’est envoyé, et la
transcription est enregistrée comme note, « Transcript of reunion.m4a », une
ligne par passage avec son heure (`[00:12:40] …`). L’assistant a ensuite la
transcription pour la résumer, ou répondre à vos questions.

Un long enregistrement prend du temps : le bloc de l’outil montre où il en
est, et arrêter la conversation l’arrête. Le modèle de parole, sa taille et
la langue se choisissent dans **Réglages › Transcription**, où vous
téléchargez le modèle la première fois. Un enregistrement plus long que la
limite du module (240 minutes par défaut, dans **Réglages › Modules ›
Transcription de réunions**) est refusé. Ce qui a été dit est du
[contenu externe](external-content.md).

## Où se trouvent vos notes

Ce sont les notes propres à Kleia, conservées sur votre ordinateur sous forme
de fichiers texte brut : un fichier Markdown par note, dans le dossier `notes`
du dossier `data` du dossier d'application de Kleia :

- macOS : `~/Library/Application Support/Kleia/data/notes/`
- Windows : `%AppData%\Kleia\data\notes\`
- Linux : `~/.config/Kleia/data/notes/`

Elles ne sont pas chiffrées : toute personne qui peut ouvrir vos fichiers peut
les lire. Ouvrez-les avec n'importe quel éditeur de texte ou application
Markdown, sauvegardez-les, ou synchronisez le dossier comme n'importe quel
autre.

## Les fichiers de notes

Un fichier de note porte le nom du titre que la note avait à sa création
(`appeler-le-notaire.md` ; `idees-2.md` quand `idees.md` est déjà pris). Il
n'est pas renommé quand le titre change.

Le fichier commence par un court en-tête entre deux lignes `---`, puis vient la
note elle-même :

```md
---
id: n4k2m7qxa
title: Appeler le notaire
created: 2026-11-22T09:30:00Z
updated: 2026-11-22T09:30:00Z
---
Se renseigner sur l'**acte** de la maison.
```

- `id` est le moyen par lequel l'assistante désigne la note : laissez-le tel
  quel.
- `title` est le titre de la note ; `created` et `updated` sont les dates de
  sa création et de sa dernière modification dans Kleia, par vous ou par
  l'assistante.
- Les lignes que vous ajoutez à l'en-tête (`tags: [maison]`…) sont conservées
  quand l'assistante modifie la note.

## Modifier les notes à la main

L'assistante relit le dossier à chaque fois, donc vos modifications comptent
immédiatement :

- modifiez le texte d'une note, ou son titre dans l'en-tête, avec n'importe
  quel éditeur ;
- déposez un fichier Markdown (`.md`) dans le dossier : il devient une note,
  intitulée d'après son premier titre `# ` ou, à défaut, son nom de fichier.
  Il reçoit un en-tête la prochaine fois que l'assistante le modifie.

Les fichiers dont le nom commence par un point, et ceux qui ne sont pas en
`.md`, ne sont pas des notes.

Kleia ne s'aperçoit qu'une note que vous avez ouverte a changé que d'après sa
date `updated`. Une modification à la main qui laisse la ligne `updated`
telle quelle n'apparaît pas dans l'éditeur tant que vous n'avez pas rouvert la
note, et enregistrer la note dans Kleia la remplace.
