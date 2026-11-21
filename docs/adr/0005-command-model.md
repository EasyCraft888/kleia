# 0005 – Modèle Command pour l'exécution des outils

- Statut : acceptée
- Date : 2026-11-21

## Contexte

Règle non négociable : seul l'utilisateur décide, dans sa configuration, qu'un
outil est automatique, à confirmer ou interdit. Ni le modèle, ni un module, ni
un plugin ne peut fixer ou contourner ce niveau. Un contenu externe (email,
page web) peut contenir une injection de prompt : une session contaminée ne
doit plus déclencher d'effet de bord sans confirmation.

Laisser chaque module vérifier lui-même ses permissions expose à l'oubli. Go
n'a ni héritage ni classe abstraite pour imposer un passage obligé : il faut
l'obtenir par la composition et la visibilité des champs.

## Décision

Toute exécution d'outil passe par un type `Command` du package
`internal/command`, qui appartient au cœur :

- un module ou un plugin n'écrit que sa logique métier, via l'interface
  `Handler` (`Spec`, `Effects`, `Run`) ;
- le cœur enveloppe chaque handler dans une `Command` aux champs non
  exportés, obtenue uniquement par son constructeur ;
- le registre (`internal/registry`) n'accepte que des `*Command` ;
- `Execute` déroule toujours, dans cet ordre : intégrité (une `Command` vide
  refuse de s'exécuter), validation des arguments contre le schéma,
  résolution de la permission (contaminée + effet de bord : « automatique »
  devient « à confirmer »), refus si interdit, appel de l'Approver si à
  confirmer (arguments modifiés revalidés), exécution de `Run` avec délai
  maximum et annulation, journal quelle que soit l'issue, marquage du résultat
  non fiable par la `Command`, jamais par le handler ;
- pour un plugin, `Run` n'est qu'un relais vers le module Wasm ou le
  processus : la vérification a lieu avant que le plugin ne reçoive l'appel.
  Un appel de module par un plugin passe par la `Command` du module :
  double contrôle, chaîne d'appel complète transmise à la validation et au
  journal.

## Conséquences

- Aucun chemin d'exécution ne contourne la politique : le compilateur
  l'empêche (champs non exportés), et un test parcourt tous les outils
  enregistrés pour le vérifier.
- Le noyau de sécurité tient dans deux petits packages faciles à auditer.
- Les modules restent simples : pas de code de permission à écrire.
- Un comportement uniforme pour les modules et les plugins : journal,
  délais, annulation, contamination.
- Contrepartie : toute évolution du déroulé touche le cœur ; elle doit être
  couverte par les tests de non-contournement.
