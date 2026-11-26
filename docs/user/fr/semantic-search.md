# Recherche sémantique

Avec la recherche sémantique, l'assistante cherche dans vos propres notes et
documents par le sens, et pas seulement par mot-clé : demander « qu'avons-nous
décidé sur le budget ? » retrouve le paragraphe sur « les chiffres du
trimestre », en français comme en anglais. Vous choisissez ce qui est indexé ;
rien d'autre n'est jamais lu.

## Choisir ce qui est indexé

Ouvrez **Réglages › Recherche sémantique** et cliquez sur **Ajouter des
fichiers ou des dossiers** : choisissez un ou plusieurs fichiers et dossiers
dans la fenêtre qui s'ouvre. Kleia les indexe en arrière-plan ; chacun indique
combien de fichiers et de passages il contient, ou **Introuvable** quand il
n'existe plus.

Seuls les fichiers texte et Markdown sont lus (`.md`, `.markdown`, `.txt`,
`.text`, jusqu'à 2 Mo chacun). Dans un dossier, les dossiers cachés (`.git`…)
et les dossiers propres à Kleia sont ignorés.

Kleia remarque une modification en quelques minutes et n'indexe que les
fichiers dont le contenu a changé. L'indexation reprend là où elle s'était
arrêtée après un redémarrage.

Pour arrêter d'indexer un fichier ou un dossier, cliquez sur sa corbeille.
Kleia cesse de le lire immédiatement, même en pleine indexation, et ce qu'il
contenait est retiré de l'index : l'assistante ne peut plus le trouver. Un
fichier que vous supprimez est retiré de l'index quand Kleia remarque le
changement.

## Suivre l'indexation

Le bloc **Indexation** indique combien de fichiers sont à jour et le fichier
en cours de lecture. Si l'indexation s'arrête, la raison est affichée (un
fournisseur qui refuse sa clé, un moteur de recherche qui ne répond pas…) ;
elle repart d'elle-même quelques minutes plus tard, ou dès que vous modifiez
les réglages.

## Le moteur de recherche

Par défaut, la recherche s'exécute **sur cet ordinateur** : rien ne le quitte.
La première fois que quelque chose est indexé, Kleia télécharge une seule fois
son modèle de recherche (environ 350 Mo) ; le téléchargement affiche sa
progression. Le moteur ne démarre ensuite que lorsqu'il est nécessaire et
s'arrête après une minute sans requête.

Vous pouvez choisir **Avec un fournisseur** à la place : un fournisseur OpenAI,
OpenRouter, LM Studio ou Ollama que vous avez configuré dans **Fournisseurs et
modèles**, avec le nom de son modèle d'embeddings et la taille de ses
vecteurs. Avec un fournisseur dont l'adresse n'est pas sur cet ordinateur
(OpenAI, OpenRouter, un serveur de votre réseau), le contenu de chaque fichier
indexé lui est envoyé : la section vous prévient avant que vous confirmiez, et
Kleia garde la date de votre accord avec le choix. Un fournisseur à
`localhost`, `127.0.0.1` ou `::1`, ou que vous avez marqué `trusted: true`
dans le fichier de configuration, compte comme cet ordinateur (voir
[Transcription](configuration.md#transcription)).

Cliquez sur **Tester** pour vérifier un modèle avant de le choisir : Kleia lui
envoie un court texte et affiche la taille de ses vecteurs (« Ce modèle donne
des vecteurs de 1536 valeurs. »). Si vous avez laissé la taille vide, elle est
remplie pour vous ; si la taille indiquée diffère, ou si le modèle répond sans
vecteur (ce n'est pas un modèle d'embeddings), la section vous le dit. Tester
n'enregistre rien.

Changer de moteur réindexe tout, car les résultats de deux moteurs ne se
comparent pas. Kleia vous demande d'abord de confirmer ; les recherches
trouvent moins de choses tant que ce n'est pas terminé.

## Comment l'assistante l'utilise

L'assistante appelle l'outil `knowledge.search` quand vos fichiers peuvent
l'aider. Il s'exécute de lui-même, sans vous demander, car il ne lit que ce
que vous avez choisi d'indexer. Chaque résultat est un passage avec le fichier
dont il provient ; développez le bloc d'outil pour les lire.

Les passages sont du contenu de fichiers, que n'importe qui peut avoir écrit :
une fois que l'assistante les a lus, la conversation est marquée comme
contenant du contenu externe, et chaque action qui a un effet vous demande
d'abord votre accord. Voir [Contenu externe](external-content.md).

Vous pouvez désactiver l'outil dans **Réglages › Modules et plugins ›
Recherche sémantique**, ou changer sa règle dans **Permissions**.
