# Projets

Un projet regroupe des conversations qui partagent les mêmes permissions :
ce que l'assistante peut faire. Une conversation n'est dans aucun projet ou
dans un seul, et vous pouvez la déplacer. C'est vous seul qui créez et
modifiez les projets ; l'assistante ne les voit jamais, pas même leur nom.

## Créer un projet

La barre latérale liste vos projets sous **Projets**. Cliquez sur
**Nouveau projet** (le **+** à côté du titre), tapez son nom et appuyez sur
Entrée ; Échap annule. La page du projet s'ouvre. Deux projets ne peuvent
pas porter le même nom, majuscules comprises.

Cliquez sur un projet pour ouvrir sa page dans la zone principale. La
flèche à côté affiche ou masque ses conversations dans la barre latérale.
Une conversation d'un projet n'est listée que sous lui, pas parmi les
conversations épinglées ou récentes.

## La page du projet

L'en-tête montre le nom du projet. Son menu d'**actions** (les trois
points) propose :

- **Renommer** : modifiez le nom sur place, puis appuyez sur Entrée ;
- **Archiver** : le projet quitte la liste principale de la barre latérale
  et passe sous **Archivés**, en bas. Ses conversations y restent et gardent
  ses réglages, mais vous ne pouvez plus y commencer de conversation ni y en
  déplacer une. **Désarchiver** le rétablit ;
- **Supprimer** : voir [Supprimer un projet](#supprimer-un-projet).

Sous l'en-tête, la page montre les conversations du projet, puis chacun de
ses réglages dans sa propre carte.

## Les conversations d'un projet

La section **Conversations** liste les conversations du projet ; cliquez
sur l'une d'elles pour l'ouvrir. **Nouvelle conversation** commence une
conversation dans le projet : elle reçoit aussitôt les réglages du projet.

Le panneau de la conversation montre aussi le projet : dans son onglet
**Réglages** (voir [Réglages de la conversation](conversation.md#reglages)),
**Projet** indique le projet de la conversation, ou **Aucun projet**.
**Déplacer vers…** la déplace dans un autre projet, ou **Hors du projet**.

Déplacer une conversation :

- lui donne les réglages de son nouveau projet, ou aucun hors d'un projet ;
- retire ses règles de permission plus larges que ce que le nouveau projet
  permet, et les permissions « toujours » que le nouveau projet interdit ;
- oublie ses accords « Pour cette session ».

Ses propres instructions, son modèle, son périmètre de recherche et ses
fichiers ne changent pas. Le panneau dit ensuite où la conversation est
allée et ce que le déplacement a retiré, par exemple « Les règles plus
larges que ce que le projet permet ont été retirées : » suivi des règles.

Une conversation [incognito](incognito.md) ne peut jamais être dans un
projet : un projet est un lieu durable, l'incognito ne laisse pas de trace.
Tant que l'incognito ne garde l'historique qu'en mémoire, vous ne pouvez ni
commencer une conversation dans un projet, ni y déplacer une conversation
incognito.

## Supprimer un projet

**Supprimer** demande une confirmation. Un projet vide est supprimé avec
ses réglages ; c'est définitif. Quand le projet contient encore des
conversations, la fenêtre demande ce qu'elles deviennent :

- **Les sortir du projet** : elles restent, hors de tout projet, comme si
  vous aviez sorti chacune d'elles ;
- **Les supprimer aussi** : elles sont supprimées avec le projet.

## Permissions

La section **Permissions** règle ce que l'assistante peut faire dans les
conversations du projet, outil par outil, comme dans
[Réglages › Permissions](validation.md#regler-les-niveaux). Un projet est
un **plafond** :

- il peut seulement être plus strict que vos propres permissions, et ses
  conversations seulement plus strictes que le projet ;
- un outil que le projet interdit reste interdit dans toutes ses
  conversations ;
- un outil que le projet ne règle pas suit vos propres permissions ;
- une modification s'applique aussitôt à toutes les conversations du
  projet, et oublie leurs accords « Pour cette session ».

La section liste aussi les outils qui s'exécutent sans demander dans toutes
les conversations du projet, même une fois qu'elles contiennent du contenu
externe.

Quand l'assistante demande une permission, ou demande d'exécuter toujours
un outil dans une conversation avec du contenu externe, la fenêtre peut
proposer **Pour ce projet** ou **Ce projet** : la règle est enregistrée dans
le projet et vaut pour toutes ses conversations. C'est le seul moyen de
dépasser le plafond du projet, jamais vos propres permissions. Voir
[Valider les actions](validation.md#quand-l-assistante-demande-une-permission).
