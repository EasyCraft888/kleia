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

Après une phrase secrète incorrecte, Kleia vous fait patienter avant la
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
  démarre alors déverrouillé et la phrase secrète est supprimée.

Un second facteur (un code d’application d’authentification, Touch ID ou
Windows Hello) est facultatif et arrive dans une version ultérieure. Linux
ne proposera que le code d’application d’authentification.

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
puis redémarrez Kleia : il repose la première question. Vos données ne sont
pas touchées.
