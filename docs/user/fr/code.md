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
  corrige en général son code avant de le relancer.

## Ce qu'un programme peut et ne peut pas faire

Chaque exécution démarre un Python neuf, qui disparaît à la fin de
l'exécution. Rien n'est gardé d'une exécution à l'autre.

Un programme **ne peut pas** :

- lire ni écrire les fichiers de votre ordinateur ;
- joindre Internet ni votre réseau local ;
- lancer un autre programme ou une commande ;
- atteindre Kleia : vos conversations, vos réglages, vos comptes.

Il peut utiliser la bibliothèque standard de Python et les bibliothèques
fournies avec Kleia : `numpy`, `pandas`, `matplotlib`, `openpyxl`,
`XlsxWriter`, `python-docx`, `python-pptx`, `lxml` et `pillow`. Rien d'autre
ne peut être installé ; un programme qui importe une autre bibliothèque
reçoit une erreur, et l'assistant s'en passe.

## Limites

Une exécution est arrêtée, et l'assistant apprend pourquoi, quand elle :

- dure plus de **120 secondes** ;
- demande plus de **1 Gio** de mémoire ;
- affiche plus de **64 Kio** de texte.

L'assistant peut lancer au plus **10** programmes pour répondre à un message,
sous-agents compris.

La première exécution après le démarrage de Kleia prend quelques secondes de
plus : Python et ses bibliothèques se chargent. Les suivantes démarrent tout
de suite.

## Permissions

Exécuter du Python est automatique par défaut : un programme ne change rien
en dehors de lui-même. Comme pour tout outil, vous pouvez lui faire demander
votre confirmation, ou l'interdire, dans **Réglages › Permissions** avec le
motif `code.run`.

Si Python ne peut pas démarrer sur votre ordinateur, l'assistant en est
informé et répond sans lui.
