# Contacts

Kleia affiche vos contacts dans un panneau à part, et l’assistant peut les
lister, les chercher et les lire, et en créer ou en modifier pour vous.
Chaque modification demande d’abord votre accord
([Valider les actions](validation.md)).

## Vos sources de contacts

Le module Contacts lit chaque source que vous activez, quel que soit son
type, dans **Réglages › Contacts** :

- **Les contacts d’un compte Gmail ou Outlook** : le compte est déjà
  connecté pour la messagerie ; ses contacts restent désactivés tant que
  vous ne les activez pas, avec une connexion à part. Voir
  [Gmail](gmail.md#activer-les-contacts) et
  [Outlook](outlook.md#activer-les-contacts).
- **L’app de contacts de cet ordinateur** : Contacts sur un Mac, Outlook
  classique sous Windows, en lecture seule. Voir [Contacts et contacts
  d’Outlook classique](contacts-app.md).
- **D’autres sources que vous ajoutez vous-même** : [un serveur CardDAV ou
  un fichier vCard (.vcf)](carddav-vcf.md).

La page a deux parties :

- **Sources de contacts** liste chaque source, quel que soit son type,
  avec son nom, son type, son adresse et, quand elle échoue, la raison.
  **Ajouter un compte** ajoute celles que vous configurez vous-même :
  choisissez le type et remplissez le formulaire. **Supprimer** retire une
  source, après une confirmation qui la nomme ; les contacts restent où ils
  sont.
- **Contacts des comptes connectés** a un interrupteur pour les contacts de
  chaque compte Gmail ou Outlook. Le désactiver supprime la connexion des
  contacts ; la messagerie continue de fonctionner.

## Le panneau Contacts

**Contacts**, dans la barre latérale, ouvre vos contacts dans le panneau
latéral : les contacts de toutes les sources activées, triés par nom.
Chacun montre son nom, son organisation, sa première adresse email et la
source dont il vient.

- **Rechercher dans les contacts** affine la liste pendant la saisie : un
  nom, une adresse email, une organisation ou un numéro de téléphone (ses
  chiffres suffisent). Les accents et la casse ne comptent pas.
- **Compte**, quand plusieurs sources sont activées, garde les contacts
  d’une seule source.
- **Groupe** garde les contacts d’un groupe (un libellé Google, un dossier
  de contacts Outlook, un groupe de l’app Contacts).

Au plus 200 contacts sont listés à la fois ; quand il y en a davantage, le
panneau le dit : recherchez pour les affiner. La liste est chargée à
l’ouverture du panneau ; **Actualiser** la recharge.

Cliquez sur un contact pour ouvrir sa fiche : ses adresses email et ses
numéros de téléphone, chacun avec son libellé (domicile, travail, mobile,
autre), ses adresses postales, son organisation et son poste, son
anniversaire, ses sites web, ses groupes et sa source. Cliquer sur une
adresse email ouvre votre app de messagerie ; cliquer sur un numéro ouvre
l’app que votre système utilise pour les appels. **Retour aux contacts**
revient à la liste telle que vous l’aviez laissée.

Le panneau ne fait qu’afficher : il ne modifie rien, et les notes d’un
contact n’y sont jamais montrées. Pour créer ou modifier un contact,
demandez-le à l’assistant dans une conversation. Afficher un contact dans
le panneau ne l’apporte jamais dans une conversation.

Un contact est un contenu non fiable : ses champs sont affichés en texte
brut, chacun sur une ligne.

Quand une source ne répond pas, un bandeau la nomme avec la raison, et les
contacts des autres sources sont listés. Sans aucune source activée, le
panneau le dit et propose un bouton **Ouvrir Réglages › Contacts**.
