# Planifications

Une planification fait que Kleia vous rappelle quelque chose à une heure
donnée, une seule fois ou à un rythme régulier. Quand un rappel arrive à
échéance, Kleia envoie une notification ; la notification ne montre jamais
votre texte, seulement qu'un rappel est arrivé. Cliquez dessus pour ouvrir le
panneau des planifications sur ce rappel.

## Le panneau des planifications

Cliquez sur **Planifications** dans la barre latérale, à côté de **Tâches**,
pour ouvrir vos planifications dans le panneau latéral. Il montre une seule
liste :

- d'abord les rappels **Manquée** et ceux **Délivrée**, les plus anciens en
  premier ;
- puis ceux à venir, les plus proches en premier.

Chaque ligne montre son texte, sa date et son heure, et les actions que son
état permet :

- une planification à venir peut être annulée avec **Annuler** ;
- une planification manquée peut être lancée tout de suite avec **Lancer**,
  écartée avec **Écarter**, ou annulée avec **Annuler** ;
- un rappel délivré reste dans la liste, avec son texte, jusqu'à ce que vous
  cliquiez sur **Écarter**.

Ce que vous faites dans le panneau s'applique immédiatement, sans
l'assistante et sans confirmation : il n'y a pas d'annulation possible. Une
planification que l'assistante a créée depuis une conversation porte
l'étiquette **Agent** et un lien, **Ouvrir la conversation**.

## Ajouter un rappel

En haut du panneau, tapez ce qu'il faut vous rappeler, puis choisissez :

- **Une fois** : choisissez une date et une heure. L'heure est l'heure locale
  de votre ordinateur. Une heure déjà passée est refusée, de même qu'une
  heure que l'horloge saute lors du passage à l'heure d'été.
- **Répéter** : tapez une expression cron d'exactement cinq champs, en heure
  locale de votre ordinateur : minute, heure, jour du mois, mois, jour de la
  semaine. Par exemple, `0 9 * * 1` vous le rappelle chaque lundi à 09:00, et
  `*/30 9-17 * * 1-5` toutes les demi-heures de 09:00 à 17:30 en semaine.
  Les raccourcis comme `@daily` et les préfixes de fuseau horaire sont
  refusés.

Cliquez ensuite sur **Ajouter le rappel**. Le panneau ne crée que des
rappels : une tâche planifiée pour l'assistante se crée depuis une
conversation, en le lui demandant.

## Demander à l'assistante

Dans une conversation, vous pouvez aussi demander à l'assistante de planifier
quelque chose : « rappelle-moi demain à 9 h d'appeler la banque », ou
« chaque lundi à 09:00, résume ma boîte de réception ». Elle crée soit un
rappel, délivré comme ci-dessus, soit une tâche planifiée : à cette heure,
l'assistante reçoit de nouveau votre texte comme un message dans cette même
conversation. Une tâche planifiée ne peut pas être créée dans une
conversation incognito.

L'assistante vous demande toujours avant de créer une planification, à
chaque fois : il n'y a pas de choix « pour cette session ». Sa demande montre
le type, le texte et l'heure locale ou l'expression cron qu'elle a choisis.

## Planifications manquées

Kleia ne délivre un rappel que lorsqu'il est lancé. Un rappel arrivé à
échéance pendant que Kleia était fermé, ou pendant que votre ordinateur était
en veille plus d'une minute, est **Manquée** : il n'est pas délivré en retard
de lui-même, et Kleia vous signale une fois que des planifications ont été
manquées. Depuis le panneau :

- **Lancer** le délivre maintenant ; un rappel répété attend ensuite sa
  prochaine heure ;
- **Écarter** le met de côté : un rappel unique est supprimé, un rappel
  répété attend sa prochaine heure.

## Quand une tâche planifiée s'exécute

À son heure, une tâche planifiée envoie son texte dans sa conversation comme
si vous l'aviez tapé : le même modèle, les mêmes outils, les mêmes
confirmations. Une action qui demande votre accord vous le demande dans la
fenêtre habituelle ; si vous quittez Kleia pendant qu'elle attend, la
fenêtre disparaît et l'action n'est pas rejouée. Si la conversation est
occupée par une autre réponse, la tâche attend une minute de plus ;
annuler sa planification entre-temps l'arrête, mais une tâche déjà en cours
n'est pas arrêtée par une annulation. Quand la
réponse se termine, Kleia vous signale que la tâche est terminée, ou qu'elle
a échoué ; un clic sur la notification ouvre la conversation. Arrêter
vous-même la réponse ne signale rien. Supprimer une conversation annule ses
tâches planifiées.

## Notifications

Les rappels sont des notifications de la source **Planifications**. Dans les
réglages, parmi les notifications, désactiver **Planifications** rend vos
rappels silencieux : ils ne sont plus affichés du tout, ni dans le centre de
notifications ni en notification système.

Une permission accordée pour cette session s'applique aussi aux tâches
planifiées de cette conversation, jusqu'à ce que vous quittiez Kleia.
