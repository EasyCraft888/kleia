# Verrou

Le verrou demande une phrase secrète avant que Kleia n’affiche quoi que ce
soit. Il protège Kleia d’une personne assise au clavier de votre ordinateur
pendant que votre session est ouverte. Il n’y a ni compte Kleia ni serveur :
la phrase secrète n’existe que sur cet ordinateur.

## La première question

La première fois que Kleia démarre avec le verrou, il pose une seule fois la
question :

- **Définir une phrase secrète** : saisissez-la deux fois (au moins
  8 caractères). Kleia se verrouille alors, et la demande à chaque
  démarrage.
- **Laisser Kleia déverrouillé** : Kleia retient ce choix et ne repose pas
  la question. Vous pourrez activer le verrou plus tard dans les réglages.

Rien d’autre de Kleia n’est affiché tant que vous n’avez pas répondu.

## Déverrouiller Kleia

Tant que Kleia est verrouillé, la fenêtre affiche le formulaire de la phrase
secrète et rien d’autre : ni conversation, ni panneau, ni réglages. Saisissez
la phrase secrète et choisissez **Déverrouiller**.

Avec un second facteur, le même formulaire le demande aussi, et Kleia
vérifie les deux à la fois :

- **Application d’authentification** : saisissez le code que l’application
  affiche à cet instant dans **Code de l’application d’authentification**.
- **Touch ID** ou **Windows Hello** : choisissez **Déverrouiller avec Touch
  ID** (ou **Déverrouiller avec Windows Hello**), puis confirmez dans la
  fenêtre que votre système affiche.
- **Utiliser un code de secours** : saisissez l’un de vos codes de secours
  à la place du facteur (tirets et casse sans importance). Chaque code ne
  sert qu’une fois. Si cet ordinateur ne propose plus Touch ID ni Windows
  Hello, un code de secours permet d’entrer.

Après une phrase secrète ou un second facteur incorrect, Kleia vous fait patienter avant la
tentative suivante : une seconde, puis deux fois plus après chaque nouvelle
erreur, jusqu’à une minute. Le formulaire affiche l’attente et
**Déverrouiller** reste indisponible tant qu’elle n’est pas écoulée.
L’attente s’applique aussi après un redémarrage de Kleia. Une phrase secrète
correcte la remet à zéro. Rien n’est jamais effacé après des tentatives
incorrectes.

## Verrouiller maintenant

Quand une phrase secrète protège Kleia, **Verrouiller Kleia**, en bas de la
barre latérale à côté de **Réglages**, le verrouille aussitôt. La réponse en
cours d’écriture s’arrête, et le formulaire de déverrouillage remplace la
fenêtre. Il n’y a pas de verrouillage automatique après un temps
d’inactivité.

## Gérer le verrou

Dans **Réglages › Verrou** :

- **Activer le verrou**, quand Kleia a été laissé déverrouillé : saisissez
  deux fois une nouvelle phrase secrète. Kleia se verrouille aussitôt.
- **Changer la phrase secrète** : saisissez la phrase actuelle, puis deux
  fois la nouvelle.
- **Désactiver le verrou** : saisissez la phrase secrète actuelle. Kleia
  démarre alors déverrouillé et la phrase secrète est supprimée, avec le
  second facteur et ses codes de secours.

Chaque action ici, sauf l’activation du verrou, demande la phrase secrète
actuelle et, s’il est configuré, le second facteur (ou un code de secours).

## Second facteur

Une fois qu’une phrase secrète protège Kleia, vous pouvez ajouter un second
facteur dans **Réglages › Verrou**. Il est facultatif, et il n’y en a qu’un
à la fois :

- **Configurer une application d’authentification** (n’importe quelle
  application TOTP : sur votre téléphone ou dans un gestionnaire de mots de
  passe). Kleia affiche un QR code et le même secret en texte : scannez le
  code, ou saisissez le secret dans l’application. Kleia dessine le QR code
  lui-même ; rien n’est envoyé nulle part. Saisissez ensuite le code que
  l’application affiche et choisissez **Confirmer le code**. Tant que vous
  n’avez pas confirmé, le facteur en place reste ; **Annuler** le conserve.
- **Configurer Touch ID** sur un Mac, ou **Configurer Windows Hello** sous
  Windows : votre système vous demande de confirmer une fois, et le facteur
  est configuré. Proposé seulement quand cet ordinateur l’offre. **Linux ne
  propose que l’application d’authentification.**
- Configurer un facteur quand l’autre est en place bascule sur le nouveau :
  l’ancien cesse de fonctionner une fois le nouveau confirmé.
- **Supprimer le second facteur** : Kleia ne demande ensuite plus que la
  phrase secrète.

Touch ID ou Windows Hello ne remplacent jamais la phrase secrète : ils sont
demandés après elle. Sur un Mac, ajouter ou retirer une empreinte rend
Touch ID indisponible pour Kleia : la confirmation ne satisfait plus le
facteur. Déverrouillez avec un code de secours. **Configurer Touch ID**
n’est pas proposé tant que Touch ID est le facteur en place : choisissez
d’abord **Supprimer le second facteur** (il demande la phrase secrète et,
puisque la confirmation échoue, un autre code de secours), puis
**Configurer Touch ID** à nouveau.

Après trop d’empreintes refusées, macOS bloque Touch ID jusqu’à ce que vous
saisissiez le mot de passe de votre compte Mac : d’ici là, Kleia ne voit pas
Touch ID, et seul un code de secours satisfait le facteur.

## Codes de secours

La configuration d’un second facteur affiche **dix codes de secours, une
seule fois**. Conservez-les en lieu sûr, hors de cet ordinateur, puis
choisissez **J’ai conservé ces codes** : Kleia ne les affichera plus.
Chaque code déverrouille Kleia une fois à la place du facteur ; utiliser le
dernier ne supprime pas le facteur. Configurer à nouveau un facteur donne
dix nouveaux codes, et les anciens cessent de fonctionner.

## Ce que le verrou ne fait pas

- Il ne chiffre rien. Vos notes, conversations, journal et réglages restent
  tels quels sur le disque : quiconque peut lire vos fichiers peut lire ceux
  de Kleia. C’est le compte de votre ordinateur qui protège le disque.
- Il n’arrête pas quelqu’un qui peut lancer des programmes dans votre
  session.
- Le travail déjà lancé en arrière-plan continue pendant que Kleia est
  verrouillé (l’indexation, un serveur MCP, une vérification planifiée) ; seules la
  fenêtre et ses actions sont bloquées.

## Phrase secrète oubliée

Kleia ne peut pas la retrouver. La phrase secrète est conservée, sous forme
d’empreinte uniquement, dans le trousseau de votre système (Trousseau sur
macOS, Gestionnaire d’identification sur Windows, Secret Service sur Linux),
sous le service `Kleia` et le nom `lock/passphrase`. Supprimez cette entrée,
puis redémarrez Kleia : il démarre sans le verrou. Il ne repose la première
question que s’il n’a jamais été laissé déverrouillé ; sinon, activez à
nouveau le verrou dans **Réglages › Verrou**. Vos données ne sont pas
touchées. Il en va de même si vous perdez à la fois votre second facteur et
vos codes de secours : définir une nouvelle phrase secrète supprime l’ancien
facteur.

## Entrée du second facteur endommagée

Si l’entrée du second facteur dans le trousseau ne peut plus être lue
(service `Kleia`, nom `lock/factor`), Kleia refuse tout second facteur et
tout code de secours, alors que le formulaire de déverrouillage ne demande
que la phrase secrète : la bonne phrase secrète est quand même refusée, et
rien dans Kleia ne permet de passer. Supprimez cette entrée dans le trousseau
de votre système, puis déverrouillez avec la phrase secrète seule. La phrase
secrète protège toujours Kleia ; configurez à nouveau le second facteur dans
**Réglages › Verrou**.
