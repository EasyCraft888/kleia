# Tâches

Demandez à l'assistante d'ajouter, lister, modifier, terminer ou supprimer vos
tâches : « ajoute *appeler le notaire* pour le 30 novembre, priorité haute »,
« qu'est-ce qu'il me reste à faire ? », « j'ai appelé le notaire ». Chaque
tâche a un titre, et peut avoir une échéance et une priorité (basse, normale ou
haute ; normale par défaut).

L'assistante modifie vos tâches d'elle-même, sans demander votre validation,
sauf si vous avez changé cette règle dans la
[configuration](configuration.md#regles-de-validation). Après avoir lu du
contenu venu de l'extérieur (voir [Contenu externe](external-content.md)),
chaque modification demande d'abord votre validation.

## Le panneau des tâches

Cliquez sur **Tâches** dans la barre latérale pour ouvrir vos tâches dans le
panneau latéral :

- les tâches à faire, dans l'ordre du fichier de tâches ; activez **Afficher
  les tâches faites** pour voir aussi celles qui sont terminées ;
- cochez une case pour marquer une tâche comme faite, décochez-la pour la
  rouvrir ;
- une échéance dépassée est affichée **En retard**, celle du jour
  **Aujourd'hui** ; une priorité haute ou basse est affichée sous forme
  d'étiquette (la priorité normale n'affiche rien) ;
- survolez une tâche et cliquez sur la corbeille pour la supprimer ;
- en haut, saisissez un titre et appuyez sur Entrée (ou sur **+**) pour
  ajouter une tâche ; choisissez d'abord une échéance et une priorité si vous
  le souhaitez.

Avec des projets, **Projet** garde les tâches d'un projet, ou d'aucun, et
le menu de projet de chaque tâche la déplace (voir
[Projets](projects.md#notes-taches-et-memoire)).

Ce que vous faites dans le panneau s'applique immédiatement, sans
l'assistante et sans validation.

## Dans la conversation

Quand l'assistante ajoute, liste, modifie ou termine des tâches, sa réponse
montre les tâches concernées avec leur case à cocher : vous pouvez les cocher
directement là. Elles montrent toujours l'état actuel : une tâche que vous
cochez dans le panneau, ou que l'assistante termine plus tard, est cochée
partout. Une tâche supprimée est affichée « Tâche supprimée ».

Le panneau et la conversation suivent chaque modification, la vôtre ou celle
de l'assistante, ainsi que vos modifications du fichier de tâches quand vous
revenez dans Kleia.

## Le fichier de tâches

Vos tâches sont conservées sur votre ordinateur, dans un seul fichier texte que
vous pouvez ouvrir et modifier avec n'importe quel éditeur de texte :
`tasks.md`, dans le dossier `data` du dossier d'application de Kleia :

- macOS : `~/Library/Application Support/Kleia/data/tasks.md`
- Windows : `%AppData%\Kleia\data\tasks.md`
- Linux : `~/.config/Kleia/data/tasks.md`

C'est une liste de contrôle Markdown, une tâche par ligne :

```md
# Tasks

- [ ] Appeler le notaire <!-- id=t1 due=2026-11-30 priority=high -->
- [x] Renouveler le passeport <!-- id=t2 -->
- [ ] Acheter des timbres <!-- id=t3 priority=low -->
```

- `[ ]` est une tâche à faire, `[x]` une tâche faite.
- Le commentaire en fin de ligne contient l'identifiant de la tâche (c'est par
  lui que l'assistante désigne une tâche), son échéance (année-mois-jour), sa
  priorité et son projet. Une tâche sans échéance n'a pas de `due`, une tâche
  de priorité normale pas de `priority`, une tâche rattachée à aucun projet
  pas de `project`. Les lecteurs Markdown masquent le commentaire.

## Modifier le fichier à la main

L'assistante relit le fichier à chaque fois, donc vos modifications comptent
immédiatement :

- cochez une case (`[x]`) pour marquer une tâche comme faite, ou décochez-la
  pour la rouvrir ;
- ajoutez une ligne `- [ ] Arroser les plantes` : elle devient une tâche, et
  reçoit son identifiant la prochaine fois que l'assistante modifie la liste ;
- les titres, les notes et les lignes vides sont à vous : l'assistante les
  laisse tels quels, là où ils sont.

Gardez chaque tâche sur une seule ligne, et laissez les identifiants tels
quels : deux tâches avec le même identifiant, la seconde en reçoit un nouveau.
Quand la tâche qui a l'identifiant le plus élevé est supprimée, la prochaine
nouvelle tâche peut réutiliser cet identifiant.

Le fichier est toujours écrit en une seule fois : si quelque chose se passe mal
pendant l'enregistrement, la version précédente reste intacte.
