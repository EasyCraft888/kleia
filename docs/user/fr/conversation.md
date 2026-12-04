# Réglages de la conversation

Chaque conversation a ses propres réglages : les fichiers qu'elle a produits
ou reçus, l'endroit où l'assistante cherche, ce que l'assistante peut faire,
et le modèle qui répond avec quelles instructions. C'est vous qui les
changez ; l'assistante ne les lit ni ne les modifie jamais.

## Ouvrir le panneau de la conversation

Cliquez sur le bouton **Réglages de la conversation** (l'icône des curseurs)
de l'en-tête de la conversation. Le panneau s'ouvre dans le panneau latéral,
à côté de l'aide, des modules et des coûts, et suit la conversation que vous
ouvrez. Il a quatre onglets : **Fichiers**, **Sources**, **Permissions** et
**Réglages** ; le panneau rouvre le dernier onglet utilisé.

## Fichiers

- **Fichiers écrits** : les fichiers que l'assistante a créés ou déplacés
  dans cette conversation, documents qu'elle a produits compris
  (présentations, tableurs…), les plus récents d'abord. Cliquez sur l'un d'eux
  pour le voir dans le panneau latéral : un fichier texte affiche son texte,
  une image ou un PDF s'affiche tel quel, et une page web s'ouvre dans la
  visionneuse de pages (voir [Artefacts](artifacts.md)).
  Tout autre fichier, une présentation ou un tableur par exemple, s'ouvre
  aussitôt dans son application habituelle ; le panneau propose alors
  **Ouvrir à nouveau** et **Afficher dans le dossier**. Kleia n'ouvre jamais
  un fichier qui pourrait lancer un programme : affichez-le plutôt dans son
  dossier. La flèche en haut à gauche du panneau latéral, **Revenir à la
  conversation**, ramène à cet onglet. Un fichier supprimé ou déplacé depuis
  est marqué **Introuvable**.
- **Pièces jointes** : les fichiers joints à vos messages, avec leur taille.

## Sources

Le périmètre de recherche de cette conversation : là où l'assistante cherche
dans vos documents, vos notes, vos conversations passées et vos emails (voir
[Recherche sémantique](semantic-search.md)). Choisissez l'un de vos
périmètres, ou **Utiliser mon périmètre par défaut**. Si le périmètre choisi
est supprimé plus tard, la conversation revient à votre périmètre par défaut
et l'onglet le signale.

## Permissions

Chaque outil, groupé par module, avec son niveau dans cette conversation :
**Automatique**, **À confirmer** ou **Interdit**, valeurs par défaut intégrées
comprises (voir [Valider les actions](validation.md)).

- Une conversation peut seulement être **plus stricte** que vos propres
  permissions : les niveaux plus permissifs que les vôtres sont grisés.
  Interdisez par exemple `email.send` dans une conversation qui lit des
  emails non fiables.
- Un outil dont le niveau diffère de vos réglages affiche **Par défaut :**
  et votre niveau.
- **Revenir à mes réglages par défaut** remplace les niveaux de la
  conversation par une copie de vos permissions actuelles.
- **Contraintes** sur la ligne d'un outil limite ce qu'il peut toucher dans
  cette conversation : dossiers (avec le sélecteur de dossiers de votre
  système), comptes e-mail, destinataires de `email.send`, et si une action
  hors de ces contraintes est à confirmer ou interdite (voir
  [Contraintes](configuration.md#contraintes)) ; seuls les types qui peuvent
  borner l'outil sont proposés. Vos propres contraintes
  s'affichent sous **Vos permissions n’autorisent que :**, et seuls les
  dossiers, comptes et destinataires qui y entrent sont acceptés : une
  conversation peut restreindre vos contraintes, jamais les élargir. Un outil
  interdit, ou qui ne touche ni dossier, ni compte, ni destinataire, n'en a
  pas.

Une nouvelle conversation part d'une copie de vos permissions. Quand vous
changez ensuite vos permissions dans les Réglages :

- **durcir** une règle s'applique tout de suite, dans toutes les
  conversations ;
- **assouplir** une règle ne vaut que pour les nouvelles conversations, et
  pour une conversation que vous ramenez à vos réglages par défaut.

Les autorisations « pour cette session » d'une conversation sont oubliées
quand vous changez ses permissions.

Sous **Même contaminée**, l'onglet liste les outils auxquels cette
conversation fait confiance même une fois qu'elle contient du contenu externe
(voir [Validation](validation.md#dans-une-conversation-avec-du-contenu-externe)) : choisissez un outil et
cliquez sur **Ajouter**, ou révoquez-en un avec sa corbeille. Ils s'ajoutent
à ceux de Réglages › Permissions.

## Réglages

- **Modèle** : le modèle qui répond dans cette conversation.
- **Instructions pour cette conversation** : un texte ajouté aux
  instructions de l'assistante, à partir de votre prochain message. Cliquez
  sur **Enregistrer** pour le garder.

## Conversations incognito

Une conversation incognito a les mêmes onglets. Ses réglages restent en
mémoire avec elle et disparaissent avec elle (voir
[Mode incognito](incognito.md)).
