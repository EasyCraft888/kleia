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

## Activer l'agenda

L'agenda d'un compte Gmail est désactivé par défaut : ajouter le compte ne
donne à Kleia que vos e-mails. Pour que Kleia lise et modifie aussi votre
Google Agenda :

1. Ouvrez **Réglages › Agenda** (dans les modules des réglages). La page
   liste vos comptes Gmail et Outlook connectés, chacun avec un
   interrupteur.
2. Activez l'interrupteur du compte. Votre navigateur s'ouvre sur la page
   de Google, déjà sur l'adresse du compte.
3. Connectez-vous avec **cette** adresse et autorisez l'agenda : Kleia
   demande seulement à **afficher et modifier les événements de tous vos
   agendas** et à **voir la liste de vos agendas**. Rien de la messagerie
   n'est redemandé.

Kleia conserve pour l'agenda un jeton d'actualisation à lui, dans votre
trousseau : le compte Gmail et son jeton ne sont pas modifiés. Se connecter
avec un autre compte Google est refusé (« est revenue avec un autre
compte »), tout comme une connexion qui n'autorise pas l'agenda (« n'a pas
été autorisé ») ; dans les deux cas rien n'est enregistré et la messagerie
continue de fonctionner.

Désactiver l'interrupteur efface le jeton de l'agenda de votre trousseau ;
la messagerie reste. Supprimer le compte Gmail ne désactive pas son
agenda : désactivez-le d'abord. Si vous ajoutez de nouveau un compte sous
le même nom pour une autre adresse, son ancien agenda apparaît désactivé,
« est revenue avec un autre compte » : l'activer connecte la nouvelle
adresse et remplace l'ancien agenda et son jeton.

## Activer les contacts

Les contacts d'un compte Gmail sont eux aussi désactivés par défaut. Pour
que Kleia lise vos contacts Google et en ajoute ou en modifie :

1. Ouvrez **Réglages › Contacts** (dans les modules des réglages). La page
   liste vos comptes Gmail et Outlook connectés, chacun avec un
   interrupteur.
2. Activez l'interrupteur du compte. Votre navigateur s'ouvre sur la page
   de Google, déjà sur l'adresse du compte.
3. Connectez-vous avec **cette** adresse et autorisez les contacts : Kleia
   demande seulement à **consulter, modifier, télécharger et supprimer
   définitivement vos contacts** et à **voir l'adresse e-mail principale
   de votre compte Google** (pour vérifier que vous vous êtes connecté avec
   le bon compte). Rien de la messagerie ni de l'agenda n'est redemandé.

Kleia lit vos **Mes contacts** et leurs libellés (les groupes), jamais vos
« Autres contacts » ni l'annuaire de votre organisation. Il conserve pour
les contacts un jeton d'actualisation à lui, dans votre trousseau : le
compte Gmail, son agenda et leurs jetons ne sont pas modifiés. Un autre
compte Google, ou une connexion qui n'autorise pas les contacts, est
refusé comme pour l'agenda, et rien n'est enregistré. Désactiver
l'interrupteur efface le jeton des contacts ; la messagerie et l'agenda
restent.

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
