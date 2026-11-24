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
appartient au formulaire : fermer le formulaire la supprime. Rien n'est
enregistré avant **Enregistrer**.

## Ce que Kleia conserve

- Le fichier de configuration ne contient que l'adresse :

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
  système, sous `module/email/accounts/perso/refreshtoken`. Kleia renouvelle elle-même son
  accès avec le jeton d'actualisation, et conserve le nouveau quand Google le
  remplace.
- **Supprimer** supprime le compte et son jeton du trousseau.

## Quand le compte échoue

- **Le serveur de messagerie de « perso » a refusé les identifiants** : Google
  n'accepte plus la connexion (vous avez révoqué l'accès, changé votre mot de
  passe). **Modifiez** le compte et
  **Reconnectez-vous**.
- **Le serveur de messagerie de « perso » ne répond pas** : Google est
  injoignable pour le moment ; votre connexion est conservée, réessayez plus
  tard.

## Révoquer l'accès de Kleia

Dans votre compte Google, *Sécurité › Vos connexions à des applications et
services tiers*, choisissez Kleia, puis **Supprimer toutes les
connexions**. Supprimez aussi le compte de Kleia : ses jetons sont alors
effacés de votre trousseau.
