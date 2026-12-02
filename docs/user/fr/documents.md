# Documents

Quand vous joignez un PDF, une image ou un document Office, Kleia en lit le
texte pour que le modèle puisse travailler dessus. Kleia n’a pas de lecteur
à lui : le texte des fichiers PDF, Office et des images est extrait par la
[boîte à outils Kleia](toolkit.md), un service que vous faites tourner.
**Réglages › Documents** indique si la boîte à outils lit vos documents, et
vous permet de l’activer ou de l’arrêter.

Sans la boîte à outils, Kleia ne lit un PDF ou une image qu’à travers un
modèle qui l’accepte en pièce jointe (voir
[Images et documents PDF lus par un modèle](configuration.md#images-et-documents-pdf-lus-par-un-modele)),
et ne lit aucun document Office.

## Ce que lit la boîte à outils

La section nomme les types de document que lit la boîte à outils : **PDF**
(les PDF scannés aussi, par OCR), **Images**, **Office** (Word, Excel,
PowerPoint et leurs équivalents OpenDocument) et **Livres numériques** (les
livres EPUB de vos [dossiers indexés](semantic-search.md#livres-epub)). Il
n’y a rien à choisir par type, et aucun autre lecteur à ajouter.

Le même lecteur sert les documents que vous joignez, les fichiers des
dossiers autorisés que l’assistante [lit](files.md#lire-des-documents), les
dossiers que vous indexez pour la
[recherche sémantique](semantic-search.md#documents-pdf-et-office) et les
[pièces jointes des e-mails](semantic-search.md#pieces-jointes) que vous
indexez.

## La boîte à outils Kleia

La boîte à outils Kleia est un service que vous faites tourner, par défaut
sur cet ordinateur à l’adresse `http://127.0.0.1:8765` ; son adresse est
`toolkit.url` dans le fichier de configuration (voir
[Boîte à outils auto-hébergée](toolkit.md) pour l’installer).

Par défaut, rien ne lit vos documents. Cliquez sur **Utiliser la boîte à
outils Kleia** pour qu’elle les lise ; l’[assistant de
configuration](configuration.md) du premier lancement propose le même
choix. Le changement est enregistré aussitôt et s’applique au prochain
document que vous joignez. **Ne plus lire les documents** l’arrête de
nouveau.

Tant que rien ne lit un type de document, un document de ce type est refusé
quand vous le joignez, avec un message qui nomme son type et renvoie à
**Réglages › Documents**. Un PDF fait exception : il est gardé, pour un
modèle qui lit lui-même les PDF, et sa pastille indique que son texte n’a
pas pu être lu ; envoyé à un modèle qui ne lit pas les PDF, il est refusé
avec le même message.

Quand la boîte à outils ne répond pas, un document qu’elle devrait lire est
refusé avec un message indiquant que le serveur n’a pas répondu : rien
d’autre ne le lit à sa place.

## Les documents qui quittent cet ordinateur

Sur cet ordinateur, la boîte à outils n’envoie rien ailleurs : Kleia ne
demande rien. Quand son adresse est un autre ordinateur, la section affiche
**Quitte cet ordinateur**, et **Utiliser la boîte à outils Kleia** vous
demande d’abord de confirmer que vos documents lui seront envoyés :
**Utiliser la boîte à outils** enregistre le choix, **Annuler** laisse tout
tel quel. Kleia garde la date de votre accord et ne redemande pas pour
cette adresse. L’accord vaut pour les documents que vous joignez, pour ceux
que l’assistante lit, pour ceux de vos dossiers indexés et pour les pièces
jointes de vos e-mails indexés.

La question ne vous est pas posée quand vous avez marqué la boîte à outils
comme vôtre avec `toolkit.trusted: true` :

```yaml
toolkit:
  url: http://192.168.1.20:8765
  trusted: true
```

La boîte à outils peut être choisie sans votre accord, quand vous avez
écrit son adresse à la main dans le fichier de configuration : la section
indique alors qu’elle ne lit rien tant que vous n’avez pas donné votre
accord. Cliquez sur **Donner mon accord** pour voir la même question et la
laisser lire vos documents. Kleia n’enregistre un accord que lorsque vous
le confirmez dans cette fenêtre, et une nouvelle adresse de la boîte à
outils le redemande.

## Dans le fichier de configuration

Le choix est enregistré dans le fichier de configuration sous `documents`,
que vous pouvez aussi modifier à la main :

```yaml
documents:
  provider: kleia_toolkit
  consented:
    kleia_toolkit: 2026-11-26T09:00:00Z
```

`provider` indique qui lit vos documents : `kleia_toolkit`, le seul
lecteur, ou personne quand la ligne est absente. Toute autre valeur rend le
fichier invalide. `consented` garde la date de votre accord à une boîte à
outils sur un autre ordinateur. Chaque changement de lecteur écrit une
ligne dans le journal de Kleia.

Les versions précédentes de Kleia choisissaient une liste de lecteurs pour
chaque type de document, sous `documents.routes`. Kleia ne lit plus cette
table : au premier lancement il la retire du fichier et vous le dit une
fois. Si la table envoyait un type de document à `kleia_toolkit`, la boîte
à outils continue de lire vos documents (`provider: kleia_toolkit` est
écrit pour vous) ; sinon rien ne les lit tant que vous n’avez pas choisi la
boîte à outils.
