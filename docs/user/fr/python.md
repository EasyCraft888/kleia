# Scripts Python

Le module **Python** permet à l’assistante de lancer un court script Python
qu’elle écrit, pour calculer plutôt que deviner : le total d’une colonne,
une moyenne, un écart entre deux dates, une conversion. Il est désactivé
tant que vous ne l’activez pas dans **Réglages › Modules**.

## Ce qu’un script peut faire

Un script s’exécute en Python 3, avec sa seule bibliothèque standard
(`csv`, `json`, `statistics`, `decimal`, `fractions`, `datetime`, `re`…).
Rien ne peut être installé, et des bibliothèques comme numpy ou pandas ne
sont pas disponibles. L’assistante reçoit ce que le script affiche, coupé à
64 Kio par sortie.

Un script s’exécute dans Kleia, pas comme un programme de votre
ordinateur :

- il ne voit **aucun de vos dossiers** : un chemin de votre ordinateur, un
  chemin qui sort de son propre espace ou un lien vers l’un d’eux sont tous
  refusés ;
- il n’a **pas de réseau** : il ne peut ouvrir aucune connexion, ni vers
  internet ni vers votre propre ordinateur ;
- il dispose d’un `/tmp` privé pour ses fichiers de travail, **effacés** à
  la fin du script ; l’assistante en est avertie, et n’en reçoit jamais le
  contenu. Il contient 256 Mio de fichiers au plus ;
- il s’arrête à **256 Mio de mémoire** et au bout de **60 secondes**.
  Arrêter la conversation l’arrête aussi. Deux scripts s’exécutent à la
  fois au plus : un troisième, d’une autre conversation, attend que l’un
  d’eux se termine ;
- `time.sleep` rend la main aussitôt : un script ne peut pas attendre.

## Pourquoi il s’exécute sans demander

Comme un script ne lit rien de vos données et ne modifie rien, il
s’exécute seul : pas de fenêtre de validation. Ce qu’il affiche ne compte
pas comme du [contenu externe](external-content.md) : le script est celui
de l’assistante. Une règle de votre cru l’emporte toujours : réglez
`python.run` sur « À confirmer » dans
[les niveaux](validation.md#regler-les-niveaux) pour valider chaque script.

Pour un script qui doit travailler sur vos fichiers ou lancer un
programme, l’assistante utilise [Bash](programs.md#bash), qui demande à
chaque fois.

Le journal des actions garde chaque script, son code de sortie et la
taille de sa sortie.
