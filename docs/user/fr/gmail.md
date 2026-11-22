# Gmail

Un compte Gmail lit et envoie par l'API Gmail, avec une connexion à votre
compte Google dans votre navigateur. Kleia ne fournit aucun client Google en
propre : vous en créez un, une seule fois, dans votre propre console Google
Cloud, et vous donnez son **ID client** et son **Code secret du client** à
Kleia. Cette page vous guide pas à pas.

Kleia ne fait que consulter votre boîte : elle ne marque jamais un message
comme lu, n'en étiquette, n'en déplace ni n'en supprime jamais, et ne
télécharge jamais une pièce jointe pour la décrire. Chaque email qu'elle envoie
demande d'abord votre accord
([Valider les actions](validation.md)). Gmail range lui-même ce que vous
envoyez dans son dossier Envoyés : Kleia n'en enregistre aucune copie.

## Créer votre client Google

Dans la [console Google Cloud](https://console.cloud.google.com/), connecté
avec le compte Google dont Kleia lira les emails :

1. **Créez un projet** (le nom que vous voulez, par exemple « Kleia »), et
   sélectionnez-le.
2. **Activez l'API Gmail** : *API et services › Bibliothèque*, cherchez
   « Gmail API », puis **Activer**.
3. **Configurez l'écran de consentement** : *API et services › Écran de
   consentement OAuth* (ou *Google Auth Platform › Branding*). Choisissez
   l'audience **Externe**, indiquez un nom d'application et votre propre
   adresse comme contact d'assistance et contact développeur.
4. **Publiez l'application** : sous *Audience*, réglez l'état de publication
   sur **En production**. Vous n'avez pas besoin de la validation de Google
   pour votre propre usage. Laissée en **Test**, Google vous déconnecte tous
   les 7 jours.
5. **Créez le client** : *API et services › Identifiants › Créer des
   identifiants › ID client OAuth*, type d'application **Application de
   bureau**. Google affiche son **ID client** et son **Code secret du
   client** : gardez-les pour l'étape suivante.

Vous n'enregistrez aucune adresse de redirection : un client de type
Application de bureau accepte celle de Kleia, `http://127.0.0.1` sur un port
choisi à chaque connexion.

## Ajouter le compte dans Kleia

Dans **Réglages › Modules › E-mails**, sous **Comptes**, **Ajouter un
compte** :

1. Choisissez le type **Gmail** et donnez un **Nom** au compte (voir
   [Comptes email](configuration.md#comptes-email)).
2. Collez l'**ID client** et le **Code secret du client** de votre client
   Google.
3. Cliquez sur **Se connecter avec Google**. Votre navigateur ouvre la page de
   Google :
   - Google avertit qu'il **n'a pas validé cette application** : c'est votre
     propre client. Cliquez sur **Avancé**, puis sur **Accéder à** le nom de
     votre application.
   - Autorisez les deux permissions que Kleia demande : `gmail.readonly`, que
     Google affiche comme **Consulter vos messages et paramètres de
     messagerie**, et `gmail.send`, affichée comme **Envoyer des e-mails en
     votre nom**. Sans la lecture, la connexion est refusée ; sans l'envoi, le
     compte lit mais ne peut pas envoyer, et le test de connexion le dit.
   - Le navigateur affiche ensuite une coche : vous pouvez fermer l'onglet.
4. Le formulaire affiche **Connecté en tant que** votre adresse Gmail, en
   lecture seule : c'est celle que Google indique. Cliquez sur
   **Enregistrer**.

Le compte ne peut pas être enregistré avant d'être connecté. La connexion
appartient au formulaire : fermer le formulaire, ou changer l'ID client, la
supprime. Rien n'est enregistré avant **Enregistrer**.

## Ce que Kleia conserve

- Le fichier de configuration contient l'ID client et l'adresse :

  ```yaml
  modules:
    email:
      accounts:
        perso:
          kind: gmail
          config:
            clientId: 1234-abcd.apps.googleusercontent.com
            address: alice@gmail.com
  ```

- Le code secret du client et le jeton d'actualisation de Google sont
  uniquement dans le trousseau du système, sous
  `module/email/accounts/perso/clientsecret` et
  `module/email/accounts/perso/refreshtoken`. Kleia renouvelle elle-même son
  accès avec le jeton d'actualisation, et conserve le nouveau quand Google le
  remplace.
- **Supprimer** supprime le compte et les deux secrets du trousseau.

## Quand le compte échoue

- **Le serveur de messagerie de « perso » a refusé les identifiants** : Google
  n'accepte plus la connexion (vous avez révoqué l'accès, changé votre mot de
  passe, ou l'application est encore en **Test**). **Modifiez** le compte et
  **Reconnectez-vous**.
- **Le serveur de messagerie de « perso » ne répond pas** : Google est
  injoignable pour le moment ; votre connexion est conservée, réessayez plus
  tard.

## Révoquer l'accès de Kleia

Dans votre compte Google, *Sécurité › Vos connexions à des applications et
services tiers*, choisissez votre application, puis **Supprimer toutes les
connexions**. Supprimez aussi le compte de Kleia : ses jetons sont alors
effacés de votre trousseau.
