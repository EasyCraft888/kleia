# Documents

Quand vous joignez un PDF, une image, un document Office ou un autre
fichier, Kleia en lit le texte pour que le modèle puisse travailler dessus.
**Réglages › Documents** choisit, pour chaque type de document, les modules
qui le lisent et dans quel ordre.

## Les modules de chaque type

La section liste cinq types : **PDF**, **Images**, **Office** (Word,
Excel, PowerPoint et leurs équivalents OpenDocument), **Livres numériques**
(les livres EPUB de vos [dossiers indexés](semantic-search.md#livres-epub))
et **Autres**. Sous
chaque type, ses modules sont essayés de haut en bas : quand l’un ne peut
pas lire un document (il ne lit pas ce type, il n’est pas configuré, ou il
n’y trouve aucun texte, comme dans un PDF scanné), le suivant est sollicité.
Kleia n’ajoute jamais de module de lui-même.

Chaque module affiche son état : **Prêt**, **Non configuré** (son programme,
sa clé ou son adresse manque) ou **Compte requis**. Un module marqué
**Quitte cet ordinateur** envoie les documents à un service hors de votre
ordinateur.

Par défaut, aucun type n’a de module : Kleia n’a pas de lecteur à lui, et
ne lit aucun document tant que vous n’avez pas choisi un module pour son
type, la [boîte à outils Kleia](#la-boite-a-outils-kleia) en premier :
**Utiliser la boîte à outils Kleia** la choisit pour tous les types d’un
coup.

La liste propose `vision` (un modèle de vision), `mistral_ocr`
(Mistral OCR) et `docling` (un docling-serve que vous hébergez). Ils sont marqués **Quitte cet
ordinateur** : Kleia demande donc votre accord avant qu’ils ne lisent quoi
que ce soit. Ils affichent pour l’instant **Non configuré** : cette version
n’a pas encore de formulaire pour les configurer.

La liste propose aussi la **Boîte à outils Kleia**, toujours **Prête** : elle
lit les PDF, les PDF scannés, les images, les documents Office et les
livres EPUB sur la boîte à outils que vous faites tourner (voir
[La boîte à outils Kleia](#la-boite-a-outils-kleia)).

## Changer l’ordre

- **Ajouter à …** : choisissez un module dans la liste sous un type, puis
  cliquez sur le bouton pour l’ajouter à la fin.
- Les flèches montent ou descendent un module : le premier est sollicité en
  premier.
- La corbeille retire un module du type.

Chaque changement est enregistré aussitôt et s’applique au prochain
document que vous joignez.

Quand aucun module ne lit un type, un document de ce type est refusé quand
vous le joignez, avec un message qui nomme son type et renvoie à
**Réglages › Documents**. Le PDF fait exception : il est gardé, pour un
modèle qui lit lui-même les PDF, et sa puce indique que son texte n’a pas
pu être lu ; envoyé à un modèle qui ne lit pas les PDF, il est refusé avec
le même message.

## Les documents qui quittent cet ordinateur

La première fois que vous ajoutez un module distant, à n’importe quel type,
Kleia vous demande de confirmer que vos documents lui seront envoyés :
**Ajouter le module** enregistre le changement, **Annuler** laisse la liste
telle quelle. Kleia garde la date de votre accord et ne redemande pas pour
ce module, même pour un autre type.
L’accord vaut pour les documents que vous joignez, pour ceux des dossiers
que vous indexez pour la [recherche sémantique](semantic-search.md#documents-pdf-et-office),
pour les [pièces jointes des e-mails](semantic-search.md#pieces-jointes) que
vous indexez, et pour les fichiers des dossiers autorisés que l’assistante
[lit](files.md#lire-des-documents) : tous sont envoyés au module.

Un module distant peut être listé sans votre accord, quand vous l’avez écrit
à la main dans le fichier de configuration : il affiche alors **En attente
de votre accord** et ne lit rien, le module suivant du type est sollicité à
sa place. Cliquez sur **Donner mon accord** pour voir la même question et
le laisser lire vos documents. Kleia n’enregistre un accord que lorsque vous
le confirmez dans cette fenêtre.

## La boîte à outils Kleia

La boîte à outils Kleia est un service que vous faites tourner, par défaut
sur cet ordinateur à l’adresse `http://127.0.0.1:8765` ; son adresse est
`toolkit.url` dans le fichier de configuration. Elle lit le texte, la mise
en page et, par OCR, les scans des PDF, des images et des documents Office.

**Utiliser la boîte à outils Kleia** envoie chaque type de document à la
seule boîte à outils, et enregistre aussitôt les listes comme tout autre
changement. Sur cet ordinateur, la boîte à outils n’envoie rien ailleurs :
Kleia ne demande rien et n’envoie aucune clé. Quand son adresse est un
autre ordinateur, elle est marquée **Quitte cet ordinateur** et Kleia
demande d’abord votre accord, comme pour tout module distant, sauf si vous
l’avez marquée comme vôtre avec `toolkit.trusted: true` :

```yaml
toolkit:
  url: http://192.168.1.20:8765
  trusted: true
```

Quand la boîte à outils ne répond pas, un document qu’elle devrait lire est
refusé avec un message indiquant que le serveur n’a pas répondu : Kleia ne
l’envoie jamais à un autre module à sa place.

## Rétablir les valeurs par défaut

**Rétablir les valeurs par défaut** redonne les listes par défaut, qui
n’ont aucun module : les documents ne sont plus lus tant que vous n’en
choisissez pas un de nouveau. Les accords que vous avez donnés sont gardés.

## Dans le fichier de configuration

Les listes sont enregistrées dans le fichier de configuration sous
`documents`, que vous pouvez aussi modifier à la main :

```yaml
documents:
  routes:
    pdf: [kleia_toolkit]
    office: [kleia_toolkit]
    image: [kleia_toolkit]
    other: []
  consented:
    cloud_ocr: 2026-11-26T09:00:00Z
```

`routes` donne les identifiants des modules de chaque type, dans l’ordre
(`kleia_toolkit` est la boîte à outils Kleia) ; sans lui, Kleia utilise ses
listes par défaut, sans aucun module. Un identifiant qui n’est aucun module
de cette version de Kleia est écarté de son type, qui lit alors avec son
module suivant, et le journal de Kleia le nomme ; la section montre les
listes sans lui. Il en va de même d’`embedded`, le lecteur intégré des
versions précédentes : un fichier qui le nomme encore se charge, et ses
types lisent avec leurs autres modules, ou pas du tout. `consented` garde la date de
votre accord à chaque module distant. Un type autre que `pdf`, `image`,
`office` et `other` rend le fichier invalide. Chaque changement des listes
écrit une ligne dans le journal de Kleia, avec les seuls identifiants des
modules.
