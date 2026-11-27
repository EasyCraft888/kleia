# Agendas CalDAV et .ics

En plus des agendas de vos comptes Gmail et Outlook, le module Agenda lit
deux sources que vous ajoutez vous-même, dans **Réglages › Agenda ›
Ajouter un compte** :

- un **serveur CalDAV** (Fastmail, iCloud, Nextcloud, Radicale, Baïkal…) :
  Kleia lit et écrit ses événements ;
- un **fichier iCalendar (.ics)** de votre ordinateur, ou un dossier de
  fichiers : Kleia le lit seulement.

Chaque modification d'un événement par Kleia vous demande d'abord votre
accord ([Valider les actions](validation.md)), et n'écrase jamais un
événement modifié ailleurs depuis que Kleia l'a lu.

## Un serveur CalDAV

1. Dans **Réglages › Agenda**, cliquez sur **Ajouter un compte**, donnez-lui
   un nom et choisissez **Serveur CalDAV**.
2. Saisissez l'**adresse du serveur**. Elle doit commencer par `https://` :
   Kleia n'envoie jamais votre mot de passe sur une connexion non chiffrée,
   et refuse une adresse `http://` (« doit être joint en HTTPS »).
   L'adresse du serveur suffit (par exemple `https://caldav.fastmail.com`) :
   Kleia trouve vos agendas lui-même. Il n'envoie votre mot de passe qu'à
   l'hôte saisi ou à l'un de ses sous-domaines : si le serveur renvoie
   ailleurs, Kleia s'arrête (« Aucun calendrier CalDAV n'a été trouvé ») et
   vous saisissez l'adresse complète de vos agendas, telle que votre
   fournisseur l'indique.
3. Saisissez votre **identifiant** et votre **mot de passe**. Avec iCloud ou
   Fastmail, utilisez un mot de passe d'application créé pour Kleia dans les
   réglages de sécurité de votre compte.
4. Cliquez sur **Se connecter au serveur**. Kleia liste les agendas où vous
   pouvez écrire : choisissez l'**agenda par défaut**, là où un nouvel
   événement est créé quand aucun agenda n'est précisé.
5. Cliquez sur **Enregistrer**. Le mot de passe est gardé dans le trousseau
   du système, jamais dans `config.yaml`.

**Tester la connexion** vérifie l'adresse, le mot de passe et la présence
d'agendas sur le serveur, sans rien enregistrer.

## Un fichier ou un dossier .ics

1. Dans **Réglages › Agenda**, cliquez sur **Ajouter un compte**, donnez-lui
   un nom et choisissez **Fichier iCalendar (.ics)**.
2. Saisissez le chemin d'un fichier `.ics`, ou d'un dossier : Kleia lit
   alors chacun de ses fichiers `.ics`, pas ceux de ses sous-dossiers.
3. Cliquez sur **Enregistrer**.

Le fichier ou le dossier doit se trouver dans l'un de vos **dossiers
autorisés** (**Réglages › Dossiers autorisés**) : un autre chemin est
refusé à l'enregistrement (« n'est pas dans un dossier autorisé »), tout
comme un dossier que vous n'autorisez plus, à la lecture suivante.

Kleia relit les fichiers chaque fois qu'il consulte l'agenda : un fichier
que vous modifiez, ou qu'une autre app exporte à nouveau, est vu
aussitôt. Un tel agenda est en lecture seule : Kleia ne modifie jamais les
fichiers. Un abonnement `webcal:` n'est pas pris en charge : exportez
plutôt l'agenda dans un fichier `.ics`.
