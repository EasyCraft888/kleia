# Valider les actions

Chaque outil de Kleia (lire un fichier, envoyer un email, supprimer une
tâche…) a un niveau de validation. **Vous seul** le décidez ; ni le modèle ni
un plugin ne peut le changer.

## Les trois niveaux

| Niveau | Ce qui se passe |
| --- | --- |
| Automatique | L'action s'exécute sans vous demander. |
| À confirmer | Kleia s'arrête et vous montre l'action avant de l'exécuter. |
| Interdit | L'outil n'est même pas proposé au modèle. |

Les modules sont livrés avec des réglages prudents. Un outil de plugin est
toujours « à confirmer » tant que vous n'avez rien changé.

## Accepter ou refuser

Quand une action est « à confirmer », une fenêtre la décrit : l'outil, ses
arguments et, si un plugin est en jeu, toute la chaîne d'appel (par exemple
« le plugin Docker veut envoyer cet email »).

### Refuser

Refuser n'interrompt pas la conversation : Kleia apprend que vous avez dit non
et peut proposer une autre façon de faire.

### Arrêter

Vous pouvez arrêter Kleia à tout moment, même au milieu d'une suite d'actions.

## Régler les niveaux

Les niveaux se règlent outil par outil (`files.delete`) ou par famille
(`files.*`, `email.*`). Voir [Configuration](configuration.md#regles-de-validation).
