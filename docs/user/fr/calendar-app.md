# Calendrier et agendas d’Outlook classique

Sur un Mac, Kleia peut utiliser les événements de l’app Calendrier ; sous
Windows, ceux d’un compte d’Outlook classique. Kleia les lit et les
modifie par l’app elle-même, avec son interface d’automatisation : tout ce
que l’app affiche (iCloud, Google, Exchange ou tout autre agenda configuré
dedans), Kleia l’atteint par elle, sans mot de passe ni connexion propre.

Le type **Calendrier (Mac)** n’est proposé que sur un Mac où Calendrier
est installé, et **Agenda Outlook (classique, Windows)** que sous Windows
où Outlook classique est installé. Le savoir ne demande rien à l’app. Le
nouvel Outlook pour Windows et Outlook pour Mac ne sont jamais proposés.

## Ajouter le compte dans Kleia

Dans **Réglages › Modules › Agenda**, sous **Sources d’agenda**, **Ajouter un
compte** :

1. Choisissez le type et donnez un **Nom** au compte. Il n’y a rien à
   saisir.
2. Cliquez sur **Se connecter à Calendrier** (ou **Se connecter à
   Outlook**). L’app s’ouvre si elle était fermée et, la première fois,
   macOS demande si Kleia peut contrôler Calendrier : cliquez sur
   **Autoriser**. Outlook peut avertir qu’un programme tente d’y accéder :
   choisissez **Autoriser**.
3. Calendrier est un seul compte, avec tous les agendas que l’app
   affiche. Outlook liste ses comptes avec leurs adresses : choisissez
   celui que ce compte Kleia représente. **Enregistrer**.

Il n’y a pas de secret : rien ne va dans le trousseau du système. Le
fichier de configuration contient le nom de l’app (Calendar), ou le
StoreID du compte Outlook et son adresse.

## Ce que Kleia peut modifier

Kleia crée, modifie et supprime des événements par l’app ; chaque
modification demande d’abord votre accord
([Valider les actions](validation.md)). Il n’envoie jamais
d’invitation : un événement avec des participants est refusé.

- Avec **Calendrier**, un événement récurrent est modifié ou supprimé
  comme une série entière. Calendrier ne laisse pas une autre app modifier
  une seule occurrence : Kleia le refuse en disant que l’agenda ne peut
  pas être modifié. Faites ce changement dans Calendrier lui-même.
- Avec **Outlook classique**, une occurrence peut être modifiée ou
  supprimée seule : Outlook la garde comme une exception de sa série.
- Un agenda que vous pouvez seulement lire (abonné ou partagé) ne peut pas
  être modifié.

Calendrier ne dit pas si un événement vous montre occupé ou libre : Kleia
dit qu’il ne le sait pas.

## Quand le compte échoue

- **Kleia n’a pas été autorisé à contrôler l’app d’agenda** : sur un Mac,
  autorisez-le de nouveau dans **Réglages Système › Confidentialité et
  sécurité › Automatisation** : sous Kleia, activez **Calendrier**. Avec
  Outlook classique, choisissez **Autoriser** dans l’avertissement
  d’Outlook quand Kleia réessaie.
- **L’app d’agenda n’est pas disponible sur cet ordinateur** : l’app n’est
  pas installée ici, ou ne peut pas s’ouvrir. Avec Outlook classique,
  Outlook et Kleia doivent tourner au même niveau d’élévation.
- **L’app d’agenda ne contient plus le compte** : le compte a été retiré
  d’Outlook, ou Calendrier n’affiche aucun agenda. **Modifiez** le compte
  Kleia et reconnectez-le, ou supprimez-le.
