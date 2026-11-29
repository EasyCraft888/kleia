# Outlook

Un compte Outlook lit et envoie par Microsoft Graph, avec une connexion à votre
compte Microsoft dans votre navigateur. Il fonctionne avec les adresses
Outlook.com et Hotmail comme avec les comptes professionnels ou scolaires
Microsoft 365. Kleia ne fournit aucune application Microsoft en propre : vous
en inscrivez une, une seule fois, dans votre propre centre d'administration
Microsoft Entra, et vous donnez son **ID client** à Kleia. Il n'y a pas de code
secret du client. Cette page vous guide pas à pas.

Kleia ne fait que consulter votre boîte : elle ne marque jamais un message
comme lu, n'en déplace ni n'en supprime jamais, et ne télécharge jamais une
pièce jointe pour la décrire. Chaque email qu'elle envoie demande d'abord
votre accord ([Valider les actions](validation.md)). Exchange range lui-même ce
que vous envoyez dans son dossier Éléments envoyés : Kleia n'en enregistre
aucune copie.

## Inscrire votre application

Dans le [centre d'administration Microsoft Entra](https://entra.microsoft.com/),
connecté avec un compte autorisé à inscrire des applications :

1. **Inscrivez l'application** : *Identité › Applications › Inscriptions
   d'applications › Nouvelle inscription*. Donnez-lui le nom que vous voulez
   (par exemple « Kleia »).
2. **Choisissez qui peut se connecter** : sous *Types de comptes pris en
   charge*, choisissez **Comptes dans un annuaire organisationnel et comptes
   Microsoft personnels**. Kleia se connecte alors avec le locataire `common`,
   qui accepte n'importe quel compte professionnel, scolaire ou personnel.
3. **Définissez l'adresse de redirection** : sous *URI de redirection*,
   choisissez la plateforme **Client public/natif (mobile et bureau)** et
   saisissez `http://localhost`. Dans une application déjà inscrite :
   *Authentification › Ajouter une plateforme › Applications mobiles et de
   bureau*, redirection personnalisée `http://localhost`. Kleia se connecte sur
   un port choisi à chaque connexion, et Microsoft accepte n'importe quel port
   pour `http://localhost`.
4. **Ajoutez les permissions** : *Autorisations d'API › Ajouter une
   autorisation › Microsoft Graph › Autorisations déléguées* : `Mail.Read`,
   `Mail.Send`, `offline_access` et `User.Read`. Ajoutez aussi
   `Calendars.ReadWrite` si vous voulez [activer l'agenda](#activer-l-agenda)
   plus tard, et `Contacts.ReadWrite` pour
   [activer les contacts](#activer-les-contacts).
5. **Copiez l'ID client** : la page *Vue d'ensemble* affiche l'**ID de
   l'application (client)** : gardez-le pour l'étape suivante. Ne créez ni
   code secret du client ni certificat : Kleia ne les utilise pas.

Avec un compte professionnel ou scolaire, votre organisation peut exiger
qu'un administrateur consente à ces permissions : Microsoft indique alors que
l'application a besoin de l'approbation d'un administrateur. Demandez à votre
administrateur d'accorder son consentement dans *Autorisations d'API ›
Accorder le consentement administrateur*.

## Ajouter le compte dans Kleia

Dans **Réglages › Modules › E-mails**, sous **Comptes**, **Ajouter un
compte** :

1. Choisissez le type **Outlook** et donnez un **Nom** au compte (voir
   [Comptes email](configuration.md#comptes-email)).
2. Collez l'**ID client** de votre application. Laissez le **Locataire** sur
   `common`, sauf si votre organisation exige le sien : indiquez alors son
   domaine (par exemple `contoso.onmicrosoft.com`) ou son ID de locataire.
3. Cliquez sur **Se connecter avec Microsoft**. Votre navigateur ouvre la page
   de Microsoft :
   - Choisissez votre compte et connectez-vous.
   - Autorisez les permissions que Kleia demande : **Lire votre courrier**
     (`Mail.Read`), **Envoyer du courrier en tant que vous** (`Mail.Send`),
     **Conserver l'accès aux données auxquelles vous lui avez donné accès**
     (`offline_access`) et **Vous connecter et lire votre profil**
     (`User.Read`). Sans la lecture, la connexion est refusée ; sans l'envoi,
     le compte lit mais ne peut pas envoyer, et le test de connexion le dit.
   - Le navigateur affiche ensuite une coche : vous pouvez fermer l'onglet.
4. Le formulaire affiche **Connecté en tant que** votre adresse, en lecture
   seule : c'est celle que Microsoft indique. Cliquez sur **Enregistrer**.

Le compte ne peut pas être enregistré avant d'être connecté. La connexion
appartient au formulaire : fermer le formulaire, ou changer l'ID client ou le
locataire, la supprime. Rien n'est enregistré avant **Enregistrer**.

## Ce que Kleia conserve

- Le fichier de configuration contient l'ID client, le locataire quand vous
  en avez indiqué un, et l'adresse :

  ```yaml
  modules:
    email:
      accounts:
        office:
          kind: outlook
          config:
            clientId: 00000000-0000-0000-0000-000000000000
            address: alice@contoso.com
  ```

- Le jeton d'actualisation de Microsoft est uniquement dans le trousseau du
  système, sous `module/email/accounts/office/refreshtoken`. Kleia renouvelle
  elle-même son accès avec lui, et conserve le nouveau que Microsoft remet à
  chaque renouvellement.
- **Supprimer** supprime le compte et son jeton du trousseau.

## Recherche

Microsoft Graph donne les 100 résultats qu'il juge les plus pertinents pour une
recherche, et Kleia les trie du plus récent au plus ancien. Quand il y avait
100 résultats ou plus, Kleia le signale à l'assistante : d'autres messages, y
compris plus récents, peuvent aussi correspondre.

Microsoft Graph ne peut pas non plus rechercher selon l'état de lecture. Quand
Kleia cherche les messages non lus d'un compte Outlook, elle garde les non lus
parmi les 100 résultats les plus récents, et le signale de même à l'assistante
quand il y en avait 100 ou plus : des messages non lus plus anciens peuvent
exister.

## Pièces jointes

Un compte Outlook envoie les fichiers que vous joignez dans la même et unique
requête à Microsoft Graph que l'email lui-même. Graph n'accepte un email de
cette façon que jusqu'à sa limite d'envoi direct d'environ 3 Mo pour toute la
requête, et les fichiers y sont encodés deux fois : en pratique, **environ
1,6 Mio de fichiers** par email au plus, tous fichiers confondus. Un email
plus lourd est refusé avant l'ouverture de la fenêtre de validation, avec la
limite, et rien n'est envoyé : joignez des fichiers plus petits, ou envoyez-le
depuis un autre type de compte (jusqu'à 20 Mio). Kleia ne crée jamais de
brouillon Outlook pour contourner la limite, et ne demande jamais
l'autorisation de modifier votre boîte.

## Activer l'agenda

L'agenda d'un compte Outlook est désactivé par défaut : ajouter le compte
ne donne à Kleia que vos e-mails. L'agenda se connecte avec **votre propre
application**, celle du compte : elle doit d'abord recevoir une permission
de plus.

1. Dans le [centre d'administration Microsoft Entra](https://entra.microsoft.com/),
   ouvrez *Autorisations d'API › Ajouter une autorisation › Microsoft
   Graph › Autorisations déléguées* de votre application et ajoutez
   **`Calendars.ReadWrite`**. Avec un compte professionnel ou scolaire,
   votre administrateur devra peut-être donner à nouveau son consentement.
2. Dans Kleia, ouvrez **Réglages › Agenda** (dans les modules des
   réglages). La page liste vos comptes Gmail et Outlook connectés, chacun
   avec un interrupteur.
3. Activez l'interrupteur du compte. Votre navigateur s'ouvre sur la page
   de Microsoft, déjà sur l'adresse du compte.
4. Connectez-vous avec **cette** adresse et autorisez **Avoir un accès
   complet à vos calendriers** (`Calendars.ReadWrite`). Rien de la
   messagerie n'est redemandé.

Kleia conserve pour l'agenda un jeton d'actualisation à lui, dans votre
trousseau : le compte Outlook et son jeton ne sont pas modifiés. Sans la
permission `Calendars.ReadWrite` sur votre application, ou si vous ne
l'autorisez pas, l'agenda est refusé (« n'a pas été autorisé ») ; se
connecter avec un autre compte Microsoft est refusé aussi (« est revenue
avec un autre compte »). Dans les deux cas rien n'est enregistré et la
messagerie continue de fonctionner.

Désactiver l'interrupteur efface le jeton de l'agenda de votre trousseau ;
la messagerie reste. Supprimer le compte Outlook ne désactive pas son
agenda : désactivez-le d'abord. Si vous ajoutez de nouveau un compte sous
le même nom pour une autre adresse, son ancien agenda apparaît désactivé,
« est revenue avec un autre compte » : l'activer connecte la nouvelle
adresse et remplace l'ancien agenda et son jeton.

## Activer les contacts

Les contacts d'un compte Outlook sont eux aussi désactivés par défaut, et
se connectent également avec votre propre application :

1. Dans le [centre d'administration Microsoft Entra](https://entra.microsoft.com/),
   ajoutez à votre application la permission déléguée
   **`Contacts.ReadWrite`** (*Autorisations d'API › Ajouter une
   autorisation › Microsoft Graph › Autorisations déléguées*). Avec un
   compte professionnel ou scolaire, votre administrateur devra peut-être
   accorder de nouveau son consentement.
2. Dans Kleia, ouvrez **Réglages › Contacts** et activez l'interrupteur du
   compte. Votre navigateur s'ouvre sur la page de Microsoft, déjà sur
   l'adresse du compte.
3. Connectez-vous avec **cette** adresse et autorisez **Avoir un accès
   complet à vos contacts** (`Contacts.ReadWrite`). Rien de la messagerie
   ni de l'agenda n'est redemandé.

Kleia lit les contacts de votre dossier de contacts par défaut et des
dossiers qu'il contient (les groupes), jamais l'annuaire de votre
organisation. Il conserve pour les contacts un jeton d'actualisation à
lui, dans votre trousseau : le compte Outlook, son agenda et leurs jetons
ne sont pas modifiés. Sans la permission `Contacts.ReadWrite` sur votre
application, ou avec un autre compte Microsoft, les contacts sont refusés
et rien n'est enregistré. Désactiver l'interrupteur efface le jeton des
contacts ; la messagerie et l'agenda restent.

## Quand le compte échoue

- **Le serveur de messagerie de « office » a refusé les identifiants** :
  Microsoft n'accepte plus la connexion (vous avez révoqué l'accès, changé
  votre mot de passe, ou votre organisation a changé sa politique).
  **Modifiez** le compte et **Reconnectez-vous**.
- **Le serveur de messagerie de « office » ne répond pas** : Microsoft est
  injoignable pour le moment ; votre connexion est conservée, réessayez plus
  tard.

## Révoquer l'accès de Kleia

- Avec un compte personnel : sur
  [account.microsoft.com](https://account.microsoft.com/), *Confidentialité ›
  Accès aux applications*, supprimez votre application.
- Avec un compte professionnel ou scolaire : sur
  [myaccount.microsoft.com](https://myaccount.microsoft.com/), *Applications et
  services*, ou demandez à votre administrateur.
- Dans les deux cas, supprimer l'inscription de l'application dans le centre
  d'administration Entra révoque toutes les connexions faites avec elle.

Supprimez aussi le compte de Kleia : son jeton est alors effacé de votre
trousseau.
