# Gmail

Un compte Gmail lit et envoie par l'API Gmail, avec une connexion à votre
compte Google dans votre navigateur. Rien à préparer à l'avance : Kleia vous
connecte avec son propre client Google.

Kleia ne fait que consulter votre boîte : elle ne marque jamais un message
comme lu, n'en étiquette, n'en déplace ni n'en supprime jamais, et ne
télécharge jamais une pièce jointe pour la décrire. Chaque email qu'elle envoie
demande d'abord votre accord
([Valider les actions](validation.md)). Gmail range lui-même ce que vous
envoyez dans son dossier Envoyés : Kleia n'en enregistre aucune copie.

## Ajouter le compte

Dans **Réglages › Modules › E-mails**, sous **Comptes**, **Ajouter un
compte** :

1. Choisissez le type **Gmail** et donnez un **Nom** au compte (voir
   [Comptes email](configuration.md#comptes-email)).
2. Cliquez sur **Se connecter avec Google**. Votre navigateur ouvre la page de
   Google :
   - choisissez le compte Google dont Kleia lira les emails ;
   - si Google avertit qu'il **n'a pas validé cette application**, cliquez
     sur **Paramètres avancés**, puis sur **Accéder à Kleia** ;
   - autorisez les deux permissions que Kleia demande : `gmail.readonly`, que
     Google affiche comme **Consulter vos messages et paramètres de
     messagerie**, et `gmail.send`, affichée comme **Envoyer des e-mails en
     votre nom**. Sans la lecture, la connexion est refusée ; sans l'envoi, le
     compte lit mais ne peut pas envoyer, et le test de connexion le dit ;
   - le navigateur affiche ensuite une coche : vous pouvez fermer l'onglet.
3. Le formulaire affiche **Connecté en tant que** votre adresse Gmail, en
   lecture seule : c'est celle que Google indique. Cliquez sur
   **Enregistrer**.

Le compte ne peut pas être enregistré avant d'être connecté. La connexion
appartient au formulaire : fermer le formulaire, ou changer l'ID client, la
supprime. Rien n'est enregistré avant **Enregistrer**.

## Utiliser votre propre client Google (facultatif)

Laissez **ID client** et **Code secret du client** vides, sauf si vous voulez
que Kleia passe par un client qui vous appartient, par exemple dans une
organisation qui n'autorise que ses propres applications. Dans la
[console Google Cloud](https://console.cloud.google.com/) :

1. **Créez un projet** (le nom que vous voulez), et sélectionnez-le.
2. **Activez l'API Gmail** : *API et services › Bibliothèque*, cherchez
   « Gmail API », puis **Activer**.
3. **Configurez l'écran de consentement** : *Google Auth Platform ›
   Branding*. Choisissez l'audience **Externe** (ou **Interne** dans une
   organisation Google Workspace), indiquez un nom d'application et votre
   propre adresse comme contact d'assistance et contact développeur.
4. **Publiez l'application** : sous *Audience*, réglez l'état de publication
   sur **En production**. Laissée en **Test**, Google vous déconnecte tous
   les 7 jours.
5. **Créez le client** : *Google Auth Platform › Clients › Créer un client*,
   type d'application **Application de bureau**. Gardez son **ID client** et
   son **Code secret du client** : Google n'affiche le secret qu'une fois.

Vous n'enregistrez aucune adresse de redirection : un client de type
Application de bureau accepte celle de Kleia, `http://127.0.0.1` sur un port
choisi à chaque connexion. Collez les deux valeurs dans le formulaire du
compte **avant** de cliquer sur **Se connecter avec Google**. Un compte qui
passe du client de Kleia au vôtre, ou l'inverse, se reconnecte.

## Ce que Kleia conserve

- Le fichier de configuration contient l'adresse, et l'ID client si vous
  utilisez votre propre client :

  ```yaml
  modules:
    email:
      accounts:
        perso:
          kind: gmail
          config:
            address: alice@gmail.com
  ```

- Le jeton d'actualisation de Google est uniquement dans le trousseau du
  système, sous `module/email/accounts/perso/refreshtoken` ; avec votre
  propre client, son code secret aussi, sous
  `module/email/accounts/perso/clientsecret`. Kleia renouvelle elle-même son
  accès avec le jeton d'actualisation, et conserve le nouveau quand Google le
  remplace.
- **Supprimer** supprime le compte et ses secrets du trousseau.

## Quand le compte échoue

- **Le serveur de messagerie de « perso » a refusé les identifiants** : Google
  n'accepte plus la connexion (vous avez révoqué l'accès, changé votre mot de
  passe, ou l'application de votre propre client est encore en **Test**). **Modifiez** le compte et
  **Reconnectez-vous**.
- **Le serveur de messagerie de « perso » ne répond pas** : Google est
  injoignable pour le moment ; votre connexion est conservée, réessayez plus
  tard.

## Révoquer l'accès de Kleia

Dans votre compte Google, *Sécurité › Vos connexions à des applications et
services tiers*, choisissez Kleia (ou votre application), puis **Supprimer toutes les
connexions**. Supprimez aussi le compte de Kleia : ses jetons sont alors
effacés de votre trousseau.
