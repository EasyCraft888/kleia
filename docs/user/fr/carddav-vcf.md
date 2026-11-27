# Contacts CardDAV et .vcf

En plus des contacts de vos comptes Gmail et Outlook, le module contacts
lit deux sources que vous ajoutez vous-même, dans **Réglages › Contacts ›
Ajouter un compte** :

- un **serveur CardDAV** (iCloud, Fastmail, Nextcloud, Radicale, Baïkal…) :
  Kleia lit ses contacts, et en crée ou en modifie ;
- un **fichier vCard (.vcf)** sur votre ordinateur, ou un dossier de
  fichiers : Kleia ne fait que le lire.

Chaque modification d’un contact par Kleia vous demande d’abord votre
accord ([Approuver les actions](validation.md)), et n’écrase jamais un
contact modifié ailleurs depuis que Kleia l’a lu.

## Un serveur CardDAV

1. Dans **Réglages › Contacts**, cliquez sur **Ajouter un compte**,
   donnez-lui un nom et choisissez **Serveur CardDAV**.
2. Saisissez l’**adresse du serveur**. Elle doit commencer par
   `https://` : Kleia n’envoie jamais votre mot de passe sur une connexion
   non chiffrée, et refuse une adresse `http://` (« doit être joint en
   HTTPS »). L’adresse du serveur suffit : Kleia trouve vos carnets
   d’adresses lui-même.
3. Saisissez votre **identifiant** et votre **mot de passe**.
4. Cliquez sur **Se connecter au serveur**. Kleia liste les carnets
   d’adresses où vous pouvez écrire : choisissez le **carnet d’adresses**
   de ce compte. Kleia lit ses contacts, et y crée un nouveau contact.
   Pour lire un autre carnet du même serveur, ajoutez un autre compte.
5. Cliquez sur **Enregistrer**. Le mot de passe est gardé dans le
   trousseau du système, jamais dans `config.yaml`.

**Tester la connexion** vérifie l’adresse, le mot de passe et que le
serveur a des carnets d’adresses, sans rien enregistrer.

### iCloud

- Adresse du serveur : `https://contacts.icloud.com`
- Identifiant : l’adresse e-mail de votre compte Apple.
- Mot de passe : un **mot de passe pour app**, pas celui de votre compte
  Apple. Créez-en un sur [account.apple.com](https://account.apple.com),
  dans **Connexion et sécurité › Mots de passe pour app**, nommez-le
  « Kleia », et collez-le. L’identification à deux facteurs doit être
  activée.

### Fastmail

- Adresse du serveur : `https://carddav.fastmail.com`
- Identifiant : votre adresse Fastmail complète.
- Mot de passe : un mot de passe d’application créé dans **Settings ›
  Privacy & Security › Manage app passwords**, avec l’accès aux contacts
  (CardDAV).

### Nextcloud

- Adresse du serveur : `https://cloud.example.com/remote.php/dav`
  (l’adresse de votre serveur, suivie de `/remote.php/dav`).
- Identifiant : votre identifiant Nextcloud.
- Mot de passe : un mot de passe d’application créé dans **Paramètres
  personnels › Sécurité › Appareils et sessions**.

## Un fichier ou un dossier .vcf

1. Dans **Réglages › Contacts**, cliquez sur **Ajouter un compte**,
   donnez-lui un nom et choisissez **Fichier vCard (.vcf)**.
2. Saisissez le chemin d’un fichier `.vcf`, ou d’un dossier : Kleia lit
   alors chacun de ses fichiers `.vcf`, pas ceux de ses sous-dossiers.
3. Cliquez sur **Enregistrer**.

Le fichier ou le dossier doit être dans l’un de vos **dossiers
autorisés** (**Réglages › Dossiers autorisés**) : un autre chemin est
refusé à l’enregistrement (« n’est pas dans un dossier autorisé »), tout
comme un dossier que vous n’autorisez plus, la prochaine fois que Kleia le
lit.

Kleia relit les fichiers chaque fois qu’il consulte les contacts : un
fichier que vous modifiez, ou qu’une autre app exporte de nouveau, est vu
aussitôt. Ces contacts sont en lecture seule : Kleia ne modifie jamais les
fichiers. Une fiche que Kleia ne sait pas lire est ignorée ; les autres
sont lues.

## Groupes

Les groupes d’un contact sont ses **catégories** (les `CATEGORIES` de sa
vCard) et, sur iCloud ou un Mac, les **groupes** du carnet d’adresses qui
le contiennent. Vous pouvez demander à Kleia les contacts d’un groupe par
son nom.
