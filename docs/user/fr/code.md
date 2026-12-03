# Python

Quand une question demande un calcul, Kleia peut écrire un court programme
Python, l'exécuter et lire ce qu'il renvoie : des totaux, des moyennes, un
regroupement sur un tableau, un écart entre deux dates, un graphique. Les
chiffres de sa réponse viennent alors du programme, pas de la mémoire du
modèle.

## Ce que vous voyez

Chaque exécution apparaît dans la conversation comme un bloc d'outil
**code.run**. En dessous, Kleia affiche :

- le **Code Python** que l'assistant a écrit ;
- sa **Sortie**, ce que le programme a affiché ;
- son **Résultat**, la valeur de sa dernière ligne ;
- son **Erreur**, quand le programme a échoué. L'assistant la lit aussi, et
  corrige en général son code avant de le relancer ;
- les **Fichiers lus** par le programme, par le chemin que l'assistant a
  donné ;
- les **Fichiers produits**, par nom et taille, comme `deck.pptx · 48 ko`.
  Ils sont conservés pour cette conversation seulement, et n'ont pas de
  bouton Ouvrir ni Enregistrer : pour en garder un, l'assistant l'écrit,
  par exemple comme [artefact](artifacts.md) (voir
  [l'étape d'écriture](#fichiers-en-entree-et-en-sortie)).

Une exécution sans fichier n'affiche ni l'un ni l'autre, et une exécution
qui n'a rien produit n'affiche pas de **Fichiers produits**. Comme le reste
du bloc, les fichiers sont masqués quand la conversation affiche
[les réponses seules](interface.md#reponses-seules).

## Ce qu'un programme peut et ne peut pas faire

Chaque exécution démarre un Python neuf, qui disparaît à la fin de
l'exécution. Rien n'est gardé d'une exécution à l'autre.

Un programme **ne peut pas** :

- lire ni écrire les fichiers de votre ordinateur, sauf les copies décrites
  plus bas ;
- joindre Internet ni votre réseau local ;
- lancer un autre programme ou une commande ;
- atteindre Kleia : vos conversations, vos réglages, vos comptes.

Il peut utiliser la bibliothèque standard de Python et les bibliothèques
fournies avec Kleia : `numpy`, `pandas`, `matplotlib`, `openpyxl`,
`XlsxWriter`, `python-docx`, `python-pptx`, `lxml` et `pillow`. Rien d'autre
ne peut être installé ; un programme qui importe une autre bibliothèque
reçoit une erreur, et l'assistant s'en passe.

## Fichiers en entrée et en sortie

Un programme peut travailler sur vos fichiers et en produire de nouveaux :
un classeur de totaux tiré d'un export CSV, un document Word, une
présentation PowerPoint.

**Fichiers en entrée.** L'assistant nomme les fichiers dont le programme a
besoin. Kleia lit chacun comme l'assistant lit un fichier : seulement dans
vos [dossiers autorisés](configuration.md#dossiers-autorises) ou le
[dossier des artefacts](artifacts.md#ou-arrivent-les-fichiers), et dans les
dossiers de vos [permissions](configuration.md#regles-de-validation) pour
`code.run`. Un fichier hors de ceux-ci est refusé, et le programme ne
s'exécute pas. Le programme reçoit une **copie** de chaque fichier, dans
son dossier `/in` ; votre fichier n'est jamais modifié. Deux fichiers de
même nom reçoivent des noms distincts, comme `ventes.csv` et
`ventes (2).csv`.

Un fichier [téléchargé](external-content.md), ou un
[artefact](artifacts.md#relire-une-page) créé dans une conversation qui
avait lu du contenu externe, compte comme du contenu externe : la
conversation est traitée comme l'ayant lu, comme quand l'assistant lit ce
fichier lui-même.

**Fichiers en sortie.** L'assistant nomme les fichiers que le programme
écrit, dans son dossier `/out`. À la fin de l'exécution, Kleia garde ces
fichiers **en mémoire, pour cette conversation seulement**, et donne à
l'assistant leur nom et leur taille. Un fichier que le programme laisse
dans `/out` sans que l'assistant l'ait nommé est abandonné, et l'assistant
en est informé.

**L'étape d'écriture.** Rien n'arrive sur votre disque tant que
l'assistant n'écrit pas le fichier, dans un second temps : comme un
fichier ordinaire dans un de vos dossiers autorisés, ou comme un
[artefact](artifacts.md), par exemple une carte de classeur dans la
conversation. Cette écriture est un appel d'outil à part entière, avec vos
permissions, confirmations et dossiers habituels et le
[journal](validation.md#ce-que-garde-le-journal), et un artefact que vous
avez modifié vous-même n'est jamais écrasé sans vous le demander. Les
fichiers produits par un programme sont oubliés quand vous supprimez la
conversation, et quand Kleia se ferme ; une autre conversation ne peut pas
les écrire. Kleia en garde au plus **200 Mio**, toutes conversations
confondues : au-delà, les plus anciens sont oubliés en premier, et
l'assistant relance le programme pour refaire celui dont il a encore
besoin.

Le [journal](validation.md#ce-que-garde-le-journal) garde les chemins des
fichiers lus par une exécution, et les noms et tailles des fichiers qu'elle
a produits, jamais leur contenu.

## Limites

Une exécution est arrêtée, et l'assistant apprend pourquoi, quand elle :

- dure plus de **120 secondes** ;
- demande plus de **1 Gio** de mémoire ;
- affiche plus de **64 Kio** de texte ;
- écrit plus de **50 Mio** de fichiers, tous ensemble, parmi ceux qu'elle
  nomme : aucun n'est gardé.

Une exécution ne démarre pas quand un de ses fichiers dépasse **20 Mio**,
ou tous ensemble **50 Mio**.

L'assistant peut lancer au plus **10** programmes pour répondre à un message,
sous-agents compris.

La première exécution après le démarrage de Kleia prend quelques secondes de
plus : Python et ses bibliothèques se chargent. Les suivantes démarrent tout
de suite.

## Permissions

Exécuter du Python est automatique par défaut, comme lire un fichier : un
programme ne change rien en dehors de lui-même. Comme pour tout outil, vous
pouvez lui faire demander votre confirmation, ou l'interdire, dans
**Réglages › Permissions** avec le motif `code.run`, et borner les dossiers
d'où ses fichiers sont lus.

Si Python ne peut pas démarrer sur votre ordinateur, l'assistant en est
informé et répond sans lui.
