# Agenda

Kleia affiche vos événements dans un panneau à part, et l’assistant peut
les lister, les chercher, les créer, les modifier et les supprimer pour
vous. Chaque modification demande d’abord votre accord
([Valider les actions](validation.md)).

## Vos sources d’agenda

Le module Agenda lit chaque source que vous activez, quel que soit son
type, dans **Réglages › Agenda** :

- **L’agenda d’un compte Gmail ou Outlook** : le compte est déjà connecté
  pour la messagerie ; son agenda reste désactivé tant que vous ne
  l’activez pas, avec une connexion à part. Voir
  [Gmail](gmail.md#activer-l-agenda) et
  [Outlook](outlook.md#activer-l-agenda).
- **L’application d’agenda de cet ordinateur** : Calendrier sur un Mac,
  Outlook classique sous Windows. Voir [Calendrier et agendas d’Outlook
  classique](calendar-app.md).
- **Un serveur CalDAV** (iCloud, Fastmail, Nextcloud…) ou **un fichier ou
  un dossier .ics**. Voir [Agendas CalDAV et .ics](caldav-ics.md).

La page a deux parties :

- **Sources d’agenda** liste toutes les sources et ajoute celles que vous
  configurez vous-même : cliquez sur **Ajouter un compte**, choisissez le
  type (serveur CalDAV, fichier iCalendar, Calendrier (Mac), agenda
  Outlook (classique, Windows)) et remplissez le formulaire. **Supprimer**
  retire une source, après une confirmation qui la nomme ; les événements
  restent où ils sont.
- **Agendas des comptes connectés** a un interrupteur pour l’agenda de
  chaque compte Gmail ou Outlook. Le désactiver supprime la connexion de
  l’agenda ; la messagerie continue de fonctionner.

## Le panneau Agenda

**Agenda**, dans la barre latérale, ouvre votre agenda dans le panneau
latéral : les événements de toutes les sources activées, du début
d’aujourd’hui à sept jours plus tard, regroupés par jour. Chaque événement
affiche :

- son heure, dans votre fuseau horaire, ou **Toute la journée** ;
- son titre et son lieu ;
- son agenda et la source dont il vient.

Un événement d’une journée entière qui dure plusieurs jours s’affiche sous
chacun de ses jours dans la semaine. Un événement horaire qui passe
minuit s’affiche sous le jour où il commence, avec la date à côté de son
heure de fin (par exemple « 22:00 – sam. 28 nov. à 2:00 ») ; un événement
commencé avant aujourd’hui s’affiche sous aujourd’hui, avec la date à côté
de son heure de début.

Les jours et les heures sont ceux du fuseau horaire de votre ordinateur,
tel que Kleia le lit. La liste est chargée à l’ouverture du panneau ;
**Actualiser** la recharge.

Le panneau ne fait qu’afficher : il n’a pas de vue détaillée et ne modifie
rien. Pour créer ou modifier un événement, demandez-le à l’assistant dans
une conversation. Afficher un événement dans le panneau ne l’amène jamais
dans une conversation.

Un événement est un contenu non fiable : son titre et son lieu sont
affichés en texte brut, sur une ligne, et sa description et ses
participants ne sont pas affichés.

Quand une source ne répond pas, un bandeau la nomme avec la raison, et les
événements des autres sources sont listés. Sans aucune source activée, le
panneau le dit et propose un bouton **Ouvrir Réglages › Agenda**.
