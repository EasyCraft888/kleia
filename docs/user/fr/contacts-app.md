# Contacts et contacts d’Outlook classique

Sur un Mac, Kleia peut lire les contacts de l’app Contacts ; sous Windows,
ceux d’un compte d’Outlook classique. Kleia les lit par l’app elle-même,
avec son interface d’automatisation : tout ce que l’app affiche (iCloud,
Google, Exchange ou tout autre compte configuré dedans), Kleia l’atteint
par elle, sans mot de passe ni connexion propre.

Le type **Contacts (Mac)** n’est proposé que sur un Mac où Contacts est
installé, et **Contacts Outlook (classique, Windows)** que sous Windows où
Outlook classique est installé. Le savoir ne demande rien à l’app. Le
nouvel Outlook pour Windows et Outlook pour Mac ne sont jamais proposés.

## Ajouter le compte dans Kleia

Dans **Réglages › Modules › Contacts**, sous **Sources de contacts**,
**Ajouter un compte** :

1. Choisissez le type et donnez un **Nom** au compte. Il n’y a rien à
   saisir.
2. Cliquez sur **Se connecter à Contacts** (ou **Se connecter à
   Outlook**). L’app s’ouvre si elle était fermée et, la première fois,
   macOS demande si Kleia peut contrôler Contacts : cliquez sur
   **Autoriser**. macOS peut aussi demander si Kleia peut accéder à vos
   contacts : cliquez aussi sur **Autoriser**. Outlook peut avertir qu’un
   programme tente d’y accéder : choisissez **Autoriser**.
3. Contacts est un seul compte, avec tous les contacts que l’app affiche.
   Outlook liste ses comptes avec leurs adresses : choisissez celui que ce
   compte Kleia représente. **Enregistrer**.

Il n’y a pas de secret : rien ne va dans le trousseau du système. Le
fichier de configuration contient le nom de l’app (Contacts), ou le
StoreID du compte Outlook et son adresse.

## Ce que Kleia lit

Kleia lit les noms, l’organisation et le poste, les adresses e-mail, les
numéros de téléphone, les adresses postales, l’anniversaire, les adresses
web et les notes de chaque contact, au plus 5 000 contacts par compte.

- Avec **Contacts**, les groupes sont ceux de l’app ; un contact peut être
  dans plusieurs.
- Avec **Outlook classique**, les groupes sont les dossiers de contacts
  sous le dossier **Contacts** du compte ; un contact du dossier
  **Contacts** lui-même n’est dans aucun groupe.

Ces contacts sont en **lecture seule** : Kleia ne peut ni les créer ni les
modifier. Modifiez-les dans l’app elle-même.

## Quand le compte échoue

- **Kleia n’a pas été autorisé à contrôler l’app de contacts** : sur un
  Mac, autorisez-le de nouveau dans **Réglages Système › Confidentialité
  et sécurité › Automatisation** : sous Kleia, activez **Contacts**.
  Vérifiez aussi Kleia dans **Réglages Système › Confidentialité et
  sécurité › Contacts**. Avec Outlook classique, choisissez **Autoriser**
  dans l’avertissement d’Outlook quand Kleia réessaie.
- **L’app de contacts n’est pas disponible sur cet ordinateur** : l’app
  n’est pas installée ici, ou ne peut pas être ouverte. Avec Outlook
  classique, Outlook et Kleia doivent s’exécuter au même niveau
  d’élévation.
- **L’app de contacts ne contient plus le compte** : le compte a été
  retiré d’Outlook. **Modifiez** le compte Kleia et reconnectez-le, ou
  supprimez-le.
