# Apple Mail et Outlook classique

Sur un Mac, un compte email peut être l'un des comptes d'Apple Mail, l'app de
messagerie de macOS. Kleia lit et envoie alors par Mail lui-même, grâce à son
interface d'automatisation : tout ce que Mail peut atteindre (iCloud, un compte
Exchange ou Google configuré dans Mail, tout autre), Kleia l'atteint par son
intermédiaire, sans mot de passe ni connexion propres. Les mêmes outils, le
même panneau E-mails et la même fenêtre de validation fonctionnent dessus
comme sur vos autres comptes.

Le type **Apple Mail** n'est proposé que sur un Mac où Mail est installé.
Le déterminer ne demande rien à Mail.

Kleia ne fait que consulter votre boîte : elle ne marque jamais un message
comme lu, n'en déplace ni n'en supprime jamais, et n'enregistre jamais une
pièce jointe pour la décrire. Chaque email qu'elle envoie demande d'abord
votre accord ([Valider les actions](validation.md)). Mail range lui-même ce
qu'il envoie dans sa propre boîte Envoyés : Kleia n'en enregistre aucune
copie.

## Ajouter le compte dans Kleia

Dans **Réglages › Modules › E-mails**, sous **Comptes**, **Ajouter un
compte** :

1. Choisissez le type **Apple Mail** et donnez un **Nom** au compte (voir
   [Comptes email](configuration.md#comptes-email)). Il n'y a rien à saisir :
   à côté du bouton, le formulaire indique que Mail va s'ouvrir et que macOS
   va demander si Kleia peut le contrôler.
2. Cliquez sur **Se connecter à Mail**. Mail s'ouvre s'il était fermé et, la
   première fois, macOS demande si Kleia peut contrôler Mail : cliquez sur
   **Autoriser** (sur certaines versions, **OK**).
3. Le formulaire liste les comptes de Mail avec leurs adresses : choisissez
   celui que ce compte Kleia représente. Cliquez sur **Enregistrer**.

Un compte Kleia correspond à un compte Mail : pour en utiliser plusieurs,
ajoutez un compte Kleia pour chacun. Rien n'est enregistré avant
**Enregistrer**.

## Ce que Kleia conserve

- Le fichier de configuration contient l'identifiant que Mail donne au compte,
  jamais son nom, et son adresse :

  ```yaml
  modules:
    email:
      accounts:
        mac:
          kind: apple_mail
          config:
            appAccount: 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10
            address: alice@icloud.com
  ```

- Il n'y a aucun secret : rien ne va dans le trousseau du système. Mail garde
  lui-même les mots de passe de ses comptes.
- **Supprimer** supprime le compte Kleia ; le compte Mail n'est pas touché.

## Recherche

Une recherche dans un compte Apple Mail examine les 500 messages les plus
récents de la boîte. Quand la boîte en contient davantage, Kleia le signale à
l'assistante : des messages plus anciens peuvent aussi correspondre.

## Répondre

Une réponse passe par la fonction de réponse propre à Mail, sans ouvrir de
fenêtre, vers le message d'origine retrouvé parmi les 500 messages les plus
récents de la boîte de réception. Quand l'original n'y est plus (vous l'avez
supprimé ou déplacé dans Mail avant d'approuver la réponse), rien n'est envoyé
et l'assistante est informée que l'email a été refusé.

Mail ne communique pas à Kleia le Message-ID qu'il attribue à ce qu'il envoie :
l'assistante est informée que l'email a été envoyé, sans son Message-ID.

## Pièces jointes

Apple Mail et Outlook classique envoient les fichiers que vous joignez,
jusqu'à 20 Mio une fois encodés, comme tout compte. Kleia ne donne jamais à
l'app de messagerie votre propre fichier : une fois l'email approuvé, elle
écrit une copie privée des octets qu'elle a vérifiés dans un dossier à elle,
lisible par vous seul, dans le dossier de données de Kleia, et l'app joint
cette copie. Chaque copie garde le nom de son fichier : deux fichiers de même
nom (même à la casse près) ne peuvent pas partir dans un même email, et un tel
email est refusé avant l'ouverture de la fenêtre de validation.

- Outlook classique copie le fichier dans le message au moment de l'envoyer :
  la copie est supprimée dès qu'Outlook a terminé.
- Apple Mail peut lire le fichier un peu plus tard, pendant que le message
  attend dans sa boîte d'envoi : la copie reste jusqu'à une heure, puis Kleia
  la supprime (au prochain email avec pièces jointes, ou au prochain
  démarrage de Kleia). Quand l'email a été refusé avant que Mail ne l'envoie,
  la copie est supprimée aussitôt.

Une fois le message mis en file d'attente par Mail, Kleia est informée qu'il
a été envoyé. Si le serveur de Mail le refuse ensuite (une limite de taille
du fournisseur, par exemple), Kleia ne le voit pas : Mail affiche l'échec
dans sa boîte d'envoi.

## Quand le compte échoue

- **Kleia n'a pas été autorisé à contrôler l'app de messagerie** : sur un Mac,
  vous avez refusé l'autorisation, ou vous l'avez retirée. Autorisez-la de
  nouveau dans **Réglages Système › Confidentialité et sécurité ›
  Automatisation** : sous Kleia, activez **Mail**. Puis réessayez.
- **L'app de messagerie n'est pas disponible sur cet ordinateur** : Mail n'est
  pas installé ici, ou ne peut pas être ouvert. Le compte reste listé dans les
  réglages, et refonctionne là où se trouve Mail. Avec Outlook classique, la
  cause habituelle est qu'Outlook et Kleia s'exécutent avec des niveaux
  d'élévation différents, l'un des deux en tant qu'administrateur : lancez les
  deux de la même façon.
- **L'app de messagerie ne contient plus le compte** : le compte a été
  supprimé de Mail. **Modifiez** le compte Kleia, **connectez-vous à Mail** de
  nouveau et choisissez le compte, ou supprimez-le. Vos autres comptes
  répondent toujours.

Kleia connaît les messages par les identifiants propres à Mail : un message que
vous déplacez vers une autre boîte dans Mail peut ne plus s'ouvrir depuis une
liste antérieure.

## Outlook classique sur Windows

Sous Windows, un compte email peut de même être l'un des comptes d'Outlook
classique, l'application de bureau de Microsoft 365 et d'Office. Kleia lit et
envoie alors par Outlook lui-même, grâce à son interface d'automatisation :
tout ce qu'Outlook peut atteindre (Exchange, Outlook.com, un compte IMAP
configuré dans Outlook), Kleia l'atteint par son intermédiaire, sans mot de
passe ni connexion propres. Tout ce qui est dit plus haut sur Apple Mail vaut
pour lui, sauf indication contraire ici.

Le type **Outlook (classique, Windows)** n'est proposé que sous Windows où
Outlook classique est installé. Le nouvel Outlook pour Windows et Outlook pour
Mac ne peuvent pas être contrôlés par une autre application : ils ne sont
jamais proposés. Le déterminer ne demande rien à Outlook.

### L'avertissement d'accès par programmation d'Outlook

Quand un programme autre qu'Outlook lit des adresses ou envoie par son
intermédiaire, Outlook peut afficher un avertissement indiquant qu'*un
programme tente d'accéder à des informations d'adresse e-mail* ou *d'envoyer
un e-mail en votre nom*, et demander s'il faut l'autoriser. Il le fait quand il
juge votre antivirus obsolète, ou quand votre organisation l'exige. Kleia le
signale à côté du bouton **Se connecter à Outlook**.

- Choisissez **Autoriser** (vous pouvez autoriser l'accès pendant 10 minutes au
  plus) pour que Kleia puisse lire et envoyer. Choisissez **Refuser** et le
  compte échoue avec **Kleia n'a pas été autorisé à contrôler l'app de
  messagerie** : vos autres comptes répondent toujours. Réessayez et choisissez
  **Autoriser**.
- Quand l'avertissement revient trop souvent, mettez votre antivirus à jour :
  Outlook n'avertit plus quand il en trouve un à jour. Ses réglages se trouvent
  dans Outlook sous **Fichier › Options › Centre de gestion de la
  confidentialité › Paramètres du Centre de gestion de la confidentialité ›
  Accès par programmation**, souvent définis par votre organisation.

L'avertissement n'apparaît pas seulement sur **Se connecter à Outlook** : il
peut aussi apparaître plus tard, quand Kleia actualise la boîte de réception ou
envoie.

Sur un ordinateur géré par votre organisation, la passerelle de Kleia vers
Outlook peut être bloquée complètement : une stratégie de groupe qui définit la
stratégie d'exécution de PowerShell, ou le mode de langage restreint de
PowerShell, empêche l'exécution de ses scripts. Le compte échoue alors avec un
échec de script plutôt qu'avec l'une des raisons ci-dessus ; adressez-vous à
votre administrateur.

### Ajouter le compte dans Kleia

Dans **Réglages › Modules › E-mails**, sous **Comptes**, **Ajouter un
compte** :

1. Choisissez le type **Outlook (classique, Windows)** et donnez un **Nom** au
   compte. Il n'y a rien à saisir.
2. Cliquez sur **Se connecter à Outlook**. Outlook démarre s'il était fermé ;
   répondez **Autoriser** s'il affiche son avertissement.
3. Le formulaire liste les comptes d'Outlook avec leurs adresses : choisissez
   celui que ce compte Kleia représente. Cliquez sur **Enregistrer**.

Le fichier de configuration contient le StoreID de la boîte du compte dans
Outlook, jamais son nom, et son adresse ; il n'y a aucun secret :

```yaml
modules:
  email:
    accounts:
      pc:
        kind: outlook_classic
        config:
          appAccount: 0000000038A1BB1005E5101AA1BB08002B2A56C2
          address: alice@corp.example
```

Si vous recréez votre profil Outlook, le StoreID peut changer : **Modifiez** le
compte Kleia, **connectez-vous à Outlook** de nouveau et choisissez le compte.

### Recherche et réponse avec Outlook classique

Une recherche examine les 500 messages les plus récents de la boîte de
réception (ou du dossier désigné). Quand le dossier en contient davantage,
Kleia le signale à l'assistante : des messages plus anciens peuvent aussi
correspondre.

Une réponse passe par la fonction **Répondre** propre à Outlook, vers le
message d'origine retrouvé par son Message-ID parmi les 500 messages les plus
récents de la boîte de réception. Quand l'original n'y est plus (vous l'avez
supprimé, ou déplacé hors de la boîte de réception, avant d'approuver la
réponse), rien n'est envoyé et l'assistante est informée que l'email a été
refusé. Outlook range lui-même ce qu'il envoie dans ses Éléments envoyés et ne
communique pas à Kleia le Message-ID qu'il a attribué.

Kleia connaît les messages par les identifiants propres à Outlook : un message
que vous déplacez vers un autre magasin peut ne plus s'ouvrir depuis une liste
antérieure.
