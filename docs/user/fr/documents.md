# Documents

Quand vous joignez un PDF, une image, un document Office ou un autre
fichier, Kleia en lit le texte pour que le modèle puisse travailler dessus.
**Réglages › Documents** choisit, pour chaque type de document, les modules
qui le lisent et dans quel ordre.

## Les modules de chaque type

La section liste quatre types : **PDF**, **Images**, **Office** (Word,
Excel, PowerPoint et leurs équivalents OpenDocument) et **Autres**. Sous
chaque type, ses modules sont essayés de haut en bas : quand l’un ne peut
pas lire un document (il ne lit pas ce type, il n’est pas configuré, ou il
n’y trouve aucun texte, comme dans un PDF scanné), le suivant est sollicité.
Kleia n’ajoute jamais de module de lui-même.

Chaque module affiche son état : **Prêt**, **Non configuré** (son programme,
sa clé ou son adresse manque) ou **Compte requis**. Un module marqué
**Quitte cet ordinateur** envoie les documents à un service hors de votre
ordinateur.

Par défaut, les PDF et les documents Office sont lus par le **Lecteur
intégré**, sur cet ordinateur ; les images et les autres documents n’ont
aucun module.

À côté, la liste propose `vision` (un modèle de vision), `mistral_ocr`
(Mistral OCR) et `docling` (un docling-serve que vous hébergez). Ils sont marqués **Quitte cet
ordinateur** : Kleia demande donc votre accord avant qu’ils ne lisent quoi
que ce soit. Ils affichent pour l’instant **Non configuré** : cette version
n’a pas encore de formulaire pour les configurer.

## Changer l’ordre

- **Ajouter à …** : choisissez un module dans la liste sous un type, puis
  cliquez sur le bouton pour l’ajouter à la fin.
- Les flèches montent ou descendent un module : le premier est sollicité en
  premier.
- La corbeille retire un module du type.

Chaque changement est enregistré aussitôt et s’applique au prochain
document que vous joignez.

Quand aucun module ne lit un type, un document de ce type est refusé quand
vous le joignez, avec un message qui nomme son type. Le PDF fait exception :
il est gardé, pour un modèle qui lit lui-même les PDF, et sa puce indique
que son texte n’a pas pu être lu.

## Les documents qui quittent cet ordinateur

La première fois que vous ajoutez un module distant, à n’importe quel type,
Kleia vous demande de confirmer que vos documents lui seront envoyés :
**Ajouter le module** enregistre le changement, **Annuler** laisse la liste
telle quelle. Kleia garde la date de votre accord et ne redemande pas pour
ce module, même pour un autre type.

Un module distant peut être listé sans votre accord, quand vous l’avez écrit
à la main dans le fichier de configuration : il affiche alors **En attente
de votre accord** et ne lit rien, le module suivant du type est sollicité à
sa place. Cliquez sur **Donner mon accord** pour voir la même question et
le laisser lire vos documents. Kleia n’enregistre un accord que lorsque vous
le confirmez dans cette fenêtre.

## Rétablir les valeurs par défaut

**Rétablir les valeurs par défaut** redonne les listes par défaut. Les
accords que vous avez donnés sont gardés.

## Dans le fichier de configuration

Les listes sont enregistrées dans le fichier de configuration sous
`documents`, que vous pouvez aussi modifier à la main :

```yaml
documents:
  routes:
    pdf: [embedded]
    office: [embedded]
    image: []
    other: []
  consented:
    cloud_ocr: 2026-11-26T09:00:00Z
```

`routes` donne les identifiants des modules de chaque type, dans l’ordre
(`embedded` est le Lecteur intégré) ; sans lui, Kleia utilise ses listes
par défaut. Un identifiant qui n’est aucun module de cette version de Kleia
est écarté de son type, qui lit alors avec son module suivant, et le journal
de Kleia le nomme ; la section montre les listes sans lui. `consented` garde la date de
votre accord à chaque module distant. Un type autre que `pdf`, `image`,
`office` et `other` rend le fichier invalide. Chaque changement des listes
écrit une ligne dans le journal de Kleia, avec les seuls identifiants des
modules.
