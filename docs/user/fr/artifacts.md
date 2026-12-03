# Artefacts

En plus de répondre par du texte, l'assistante peut vous créer un fichier
que vous gardez : une petite **page web** qui montre ou calcule quelque
chose, un tableau que l'on trie, un simulateur, un graphique. Un tel fichier
est un **artefact**. C'est un fichier ordinaire de votre disque : vous
pouvez l'ouvrir, le déplacer, l'envoyer ou le supprimer avec vos propres
outils.

## Où arrivent les fichiers

Un nouvel artefact va dans le **dossier des artefacts** : `Kleia` dans votre
dossier Documents, que Kleia crée la première fois qu'il crée un fichier.
L'assistante y lit et y écrit sans que ce dossier figure parmi vos
[dossiers autorisés](configuration.md#dossiers-autorises). Changez-le dans
**Réglages › Dossiers autorisés** avec **Changer…**, ou avec
`artifacts_folder` dans le
[fichier de configuration](configuration.md#dossier-des-artefacts).

Quand vous demandez un autre endroit, l'assistante peut écrire le fichier
dans l'un de vos dossiers autorisés ; les dossiers de vos
[permissions](configuration.md#regles-de-validation) la bornent comme pour
tout fichier qu'elle écrit.

Un nouvel artefact **ne remplace jamais un fichier** : quand le nom est
pris, il reçoit un numéro, comme `rapport (2).html`.

## La carte

Chaque artefact apparaît dans la conversation sous forme de carte, avec son
nom, sa nature et sa taille, et ces actions :

- **Afficher**, pour une page web : la page s'exécute dans Kleia, dans une
  visionneuse ;
- **Ouvrir** : le fichier s'ouvre dans son application par défaut, par
  exemple votre navigateur ;
- **Afficher dans le dossier** : votre gestionnaire de fichiers s'ouvre sur
  le fichier.

Quand le fichier a été déplacé ou supprimé depuis, la carte indique **Ce
fichier n'est plus là.** et ses actions sont désactivées.

## La visionneuse

La visionneuse exécute la page dans un cadre fermé : la page n'a **aucun
accès au réseau**. Elle ne peut rien charger depuis internet, ni envoyer ce
qu'elle affiche, ni atteindre Kleia, vos conversations ou vos comptes. Ses
scripts, ses styles et ses images sont tous dans le fichier.

Pour la même raison, l'assistante écrit des pages qui contiennent tout ce
dont elles ont besoin. Une page qui charge un script, une feuille de style,
une police, une image ou un cadre depuis internet est refusée avant que
rien ne soit écrit, et l'assistante la réécrit avec la ressource incluse.
Les liens sur lesquels vous cliquez sont permis.

Kleia n'ajoute rien au fichier et ne le restreint pas sur le disque : ouverte
dans votre navigateur avec **Ouvrir**, la page s'exécute comme toute page,
avec le réseau du navigateur.

## Ce que Kleia garde

Pour chaque artefact, Kleia garde une courte fiche : où est le fichier, sa
nature, la conversation qui l'a créé, une empreinte de ce qu'il a écrit, et
si cette conversation avait lu du [contenu externe](external-content.md).
Jamais le contenu du fichier : le [journal](validation.md#ce-que-garde-le-journal) garde son
chemin, sa nature, sa taille et son empreinte.

- En [mode incognito](incognito.md), le fichier est écrit et aucune fiche
  n'est gardée.
- Supprimer une conversation supprime les fiches de ses artefacts. Les
  fichiers restent où ils sont : ils sont à vous.

## Permissions

Créer un artefact est automatique par défaut, comme créer un fichier : cela
ne remplace jamais rien. Comme pour tout outil, vous pouvez lui faire
demander votre confirmation, ou l'interdire, dans **Réglages › Permissions**
avec le motif `artifact.create`.

## Une page avec du script, depuis une conversation avec du contenu externe

Une conversation qui a lu du [contenu externe](external-content.md) a pu
être orientée vers l'écriture d'une page dont le script nuit une fois la
page ouverte. Quand une telle conversation écrit une page qui contient du
script (un élément `<script>`, un gestionnaire du type `onclick`, un lien
`javascript:`), Kleia vous demande donc d'abord, **quelles que soient vos
permissions**, sauf si l'outil est interdit. La fenêtre dit, avec les mots
de Kleia, que la page contient du script et que la conversation a lu du
contenu externe, et nomme le script trouvé. Elle ne propose que **Oui, cette
fois** : ni « Pour cette session » ni « Oui, toujours, même dans les
conversations contaminées » ne la couvre, et la page suivante demande de
nouveau. Refusée, rien n'est écrit. Le
[journal](validation.md#ce-que-garde-le-journal) note que l'action a été
demandée pour cette raison.

Une page sans script suit vos permissions habituelles, et une conversation
sans contenu externe écrit les pages avec du script comme avant.
