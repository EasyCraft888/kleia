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

La carte est un résultat, pas une étape : avec
[les réponses seules](interface.md#reponses-seules), elle reste affichée
sous la réponse, comme la ligne d'une page modifiée sur place, tandis que le
code qui a produit le fichier et les autres appels d'outils sont masqués.
Une création qui a échoué ou a été refusée n'a produit aucun fichier et
n'affiche aucune carte.

## Classeurs, documents et présentations

L'assistante crée un classeur Excel (`.xlsx`), un document Word (`.docx`)
ou une présentation PowerPoint (`.pptx`) avec
[Python](code.md#fichiers-en-entree-et-en-sortie), puis écrit le fichier
produit par le programme comme un artefact : il arrive dans le dossier des
artefacts comme une page, avec sa fiche, et apparaît sous forme de carte à
**Ouvrir** ou **Afficher dans le dossier** ; Kleia n'a pas de visionneuse
pour lui. Pour le modifier, l'assistante relance un programme et remplace le
fichier entier ; un fichier que vous avez modifié vous-même n'est jamais
écrasé sans vous le demander, comme ci-dessous. Un fichier créé dans une
conversation qui avait lu du [contenu externe](external-content.md) garde
cette marque, comme une page.

## Classeurs

Demandez un classeur avec vos mots, par exemple « fais-moi un classeur de
budget pour le voyage, une feuille pour les dépenses et une pour qui a
payé ». L'assistante l'écrit avec [Python](code.md#fichiers-en-entree-et-en-sortie) :
plusieurs feuilles si c'est utile, montants et dates en vrais nombres et
vraies dates plutôt qu'en texte, totaux en **formules** (`=SUM(B2:B9)`), y
compris d'une feuille à l'autre, et formats de nombre pour les montants, les
pourcentages et les dates. La carte propose **Ouvrir**, qui ouvre le classeur
dans votre tableur (Excel, Numbers, LibreOffice), et **Afficher dans le
dossier** ; Kleia n'en montre pas d'aperçu. Votre tableur calcule les
formules à l'ouverture du fichier.

Pour le modifier, demandez-le, dans la même conversation ou une autre :
« ajoute une ligne pour les billets de train ». L'assistante donne le
classeur en entrée à un programme, le modifie et le réécrit dans **le même
fichier** ; la carte le suit.

Une modification garde les valeurs, les formules, les styles, les formats de
nombre, les cellules fusionnées et les largeurs de colonne. Elle **perd les
graphiques, les images et les tableaux croisés dynamiques ajoutés dans votre
tableur** : la bibliothèque qu'utilise l'assistante ne les reprend pas.
L'assistante a pour consigne de vous prévenir quand le classeur peut en
contenir.

Quand vous avez enregistré le classeur dans votre tableur depuis que
l'assistante l'a écrit, Kleia demande avant de l'écraser, comme
[pour une page](#quand-vous-avez-modifie-la-page-vous-meme) : **Écrire un
nouveau fichier à côté** écrit la modification dans un nouveau fichier à côté
du vôtre, par exemple `budget (2).xlsx`, et laisse le vôtre exactement tel
quel, graphiques compris. Modifier un classeur que vous avez enregistré dans
votre tableur fait aussi **traiter la conversation comme ayant lu du
[contenu externe](external-content.md)** : Kleia ne peut plus savoir d'où
vient son contenu, comme pour [relire une page](#relire-une-page).

## Documents

Demandez un document Word, par exemple « écris-moi un rapport sur le
trimestre en document Word », et l'assistante l'écrit avec Python et la
bibliothèque `python-docx`, puis vous donne sa carte : **Ouvrir** l'ouvre
dans Word, Pages ou LibreOffice. Elle utilise les styles intégrés : un
titre, des titres de section que votre application liste dans son plan ou
son volet de navigation, des listes à puces et numérotées, des tableaux avec
une ligne d'en-tête, du gras et de l'italique.

Pour le modifier, demandez-le dans une conversation, par exemple « ajoute
un résumé à la fin » : l'assistante ouvre le fichier avec Python, fait la
modification et le remplace au même endroit. `python-docx` garde le texte,
les styles, les listes, les tableaux et les images qu'il ne touche pas ; il
ne modifie ni les modifications suivies ni les commentaires, et une
modification autour d'eux peut ne pas les garder tels que Word les montre.

Quand vous avez modifié le document dans votre application depuis que
l'assistante l'a écrit, Kleia demande d'abord, comme
[pour une page](#quand-vous-avez-modifie-la-page-vous-meme) : **Approuver**
écrase votre version, **Écrire un nouveau fichier à côté** écrit la
modification dans un nouveau document, par exemple `rapport (2).docx`, et
laisse le vôtre tel quel, et **Refuser** n'écrit rien. Kleia ne peut plus
dire d'où vient le contenu d'un document que vous avez enregistré
vous-même : la conversation qui le modifie est traitée comme ayant lu du
[contenu externe](external-content.md), comme quand elle
[relit une page](#relire-une-page).

## Présentations

Demandez une présentation, par exemple « fais-moi une présentation sur le
trimestre », et l'assistante l'écrit avec Python et la bibliothèque
`python-pptx`, puis vous donne sa carte : **Ouvrir** l'ouvre dans
PowerPoint, Keynote ou LibreOffice.

Pour utiliser votre propre modèle, nommez son fichier dans la conversation,
par exemple « utilise mon modèle Marque.potx » : un `.pptx` ou un `.potx`
dans l'un de vos [dossiers autorisés](files.md). L'assistante le donne au
programme comme tout autre fichier ; un modèle que vous avez téléchargé
fait traiter la conversation comme ayant lu du
[contenu externe](external-content.md), comme tout fichier téléchargé. Un
modèle nommé dans la conversation sert pour cette présentation.

Pour partir toujours du même modèle, choisissez-le une fois comme
[modèle de présentation par défaut](configuration.md#modele-de-presentation),
dans **Réglages › Dossiers autorisés** avec **Choisir…** : l'assistante le
donne alors au programme, sauf si vous en nommez un autre. Il est lu comme
tout autre fichier : un modèle par défaut que vous avez téléchargé fait lui
aussi traiter la conversation comme ayant lu du contenu externe. Sans
modèle, la présentation utilise le modèle par défaut, sobre, de
`python-pptx` ; de même pour un modèle par défaut que vous avez supprimé ou
qui n'est plus dans vos dossiers autorisés, et l'assistante le sait.

Chaque diapositive utilise une disposition du modèle (diapositive de titre,
titre et contenu, deux contenus, comparaison, en-tête de section…), et
chaque texte, graphique, tableau et image occupe un espace réservé de cette
disposition, là où le modèle le place ; les graphiques sont de vrais
graphiques que vous pouvez modifier dans votre application. Le texte n'est
jamais réduit pour tenir : avant d'écrire le fichier, Kleia vérifie chaque
diapositive et refuse celle dont le texte ne tiendrait pas dans son espace
réservé ou qui sort des dispositions du modèle ; rien n'est écrit, et
l'assistante raccourcit un titre à une ligne, répartit le contenu sur plus
de diapositives ou choisit une autre disposition. Les titres tiennent sur
une ligne : un titre qui passe à la ligne déborde de son espace réservé.

Pour la modifier, demandez-le dans une conversation, par exemple « ajoute
une diapositive sur les prochaines étapes » : l'assistante ouvre le fichier
avec Python, fait la modification et le remplace au même endroit ; les
diapositives qu'elle n'a pas changées ne sont pas vérifiées à nouveau.
`python-pptx` garde ce qu'il ne touche pas : les animations, les
transitions et les notes de l'orateur restent telles quelles, mais
l'assistante ne les modifie pas.

Quand vous avez modifié la présentation dans votre application depuis que
l'assistante l'a écrite, Kleia demande d'abord, comme
[pour une page](#quand-vous-avez-modifie-la-page-vous-meme) :
**Approuver** écrase votre version, **Écrire un nouveau fichier à côté**
écrit la modification dans une nouvelle présentation, par exemple
`presentation (2).pptx`, et laisse la vôtre telle quelle, et **Refuser**
n'écrit rien. La conversation qui modifie une présentation que vous avez
enregistrée vous-même est traitée comme ayant lu du
[contenu externe](external-content.md), comme pour un document.

## Modifier une page

Demandez à l'assistante de modifier une page qu'elle a créée, dans la même
conversation ou une autre, et elle modifie **le même fichier** : soit un
passage qu'elle recopie exactement depuis la page et remplace, soit la page
entière réécrite. La conversation garde un seul artefact, pas un par
modification : la modification apparaît comme une courte ligne, par exemple
**budget.html modifié**, avec **Afficher**, et la carte de la page montre sa
nouvelle taille. Une visionneuse ouverte sur la page charge d'elle-même la
nouvelle version.

La modification suit les mêmes règles qu'une nouvelle page : rien de chargé
depuis internet. Quand le passage à remplacer n'est plus dans la page, ou y
est plusieurs fois, rien n'est modifié et l'assistante en est informée ;
elle relit la page et recommence. Quand le fichier a été supprimé, rien
n'est écrit.

## Quand vous avez modifié la page vous-même

La page est votre fichier : vous pouvez la modifier avec n'importe quel
outil. Kleia s'en aperçoit, puisque le fichier ne correspond plus à
l'empreinte de ce qu'il a écrit en dernier, et **n'écrase jamais vos
modifications sans demander**, quelles que soient vos permissions, sauf si
l'outil est interdit. La fenêtre dit que le fichier a été modifié en dehors
de Kleia depuis que l'assistante l'a écrit, nomme le fichier, et propose :

- **Approuver** : la modification s'applique au fichier tel qu'il est
  maintenant. Un passage remplacé garde le reste de vos modifications ; une
  réécriture de toute la page les écrase ;
- **Écrire un nouveau fichier à côté** : la modification est écrite dans un
  nouveau fichier à côté, par exemple `budget (2).html`, avec sa propre carte,
  et votre fichier reste exactement tel que vous l'avez laissé ;
- **Refuser** : rien n'est écrit.

Elle ne propose que **Oui, cette fois** : chaque modification d'une page
modifiée demande de nouveau.

Si vous enregistrez le fichier pendant que Kleia attend votre réponse, Kleia
n'écrit rien, même après **Approuver** : l'assistante en est informée, relit
le fichier et applique la modification à votre dernière version.

## La visionneuse

La visionneuse exécute la page dans un cadre fermé : la page n'a **aucun
accès au réseau**. Seule, elle ne peut rien charger depuis internet, ni
envoyer ce qu'elle affiche, ni atteindre Kleia, vos conversations ou vos
comptes ; elle peut seulement demander à Kleia de lire des données sur les
sites que vous autorisez (voir plus bas). Ses scripts, ses styles et ses
images sont tous dans le fichier.

Pour la même raison, l'assistante écrit des pages qui contiennent tout ce
dont elles ont besoin. Une page qui charge un script, une feuille de style,
une police, une image ou un cadre depuis internet est refusée avant que
rien ne soit écrit, et l'assistante la réécrit avec la ressource incluse.
Les liens sur lesquels vous cliquez sont permis.

Kleia n'ajoute rien au fichier et ne le restreint pas sur le disque : ouverte
dans votre navigateur avec **Ouvrir**, la page s'exécute comme toute page,
avec le réseau du navigateur.

## Une page qui lit des données

Une page qui affiche des données à jour, comme des cours ou la météo, les
demande à Kleia : Kleia lit l'adresse pour la page et lui remet la réponse.
En lecture seulement (un `GET`), en `http` ou `https`. Kleia n'envoie
**aucun mot de passe, clé ni cookie** avec, et ne lit jamais une adresse de
votre ordinateur ou de votre réseau local, même par une redirection. Une
réponse fait au plus 5 Mo et 20 secondes, et une ouverture de la page fait
au plus 50 requêtes.

Cela ne fonctionne **que dans la visionneuse de Kleia** : ouverte dans votre
navigateur, la page ne reçoit aucune réponse.

La première fois qu'une page demande un site, la visionneuse vous demande,
en nommant la page et le site. Votre réponse porte sur le domaine du site :
`data.example.com` et `api.example.com` sont tous deux `example.com`. Un
nom écrit avec des lettres hors de l'alphabet latin est affiché tel que
Kleia le lit, sous sa forme `xn--` (punycode) : un site qui en imite un
autre avec des lettres ressemblantes ne passe pas pour lui.

- **Autoriser cette fois** : le domaine, jusqu'à ce que vous fermiez la
  visionneuse ;
- **Autoriser example.com, ne plus demander** : Kleia enregistre une
  [règle de permission](configuration.md#contraintes) qui laisse les pages
  lire depuis ce domaine et ses sous-domaines, sans demander. Elle vaut pour
  toute page que Kleia a créée dans une conversation sans contenu externe,
  maintenant et plus tard, même une fois la page modifiée ; vous la trouvez
  dans **Réglages › Permissions**, sur `artifact.fetch`, sous **Domaines** ;
- **Refuser** : la page apprend qu'elle ne peut pas le lire. Rien n'est
  retenu.

Pour une page créée dans une conversation qui a lu du
[contenu externe](external-content.md), ou une page que Kleia n'a pas créée
ou qui a été modifiée en dehors de Kleia, la visionneuse ne propose que
**Autoriser cette fois** et **Refuser**, et dit pourquoi : une telle page
est interrogée sur chaque domaine, même un domaine que vos règles
autorisent.

**Ne plus demander** n'est pas proposé non plus pour un site qui n'a pas de
domaine à lui (`github.io` lui-même), ni quand vos règles pour
`artifact.fetch` demandent une confirmation (une règle à `confirm`,
celle de la conversation ou `*` comprises) : cela n'assouplit jamais une
règle que vous avez écrite. Votre réponse dans la visionneuse est la seule
question : une requête que vous avez autorisée n'est jamais redemandée dans
la conversation.

Une règle qui interdit `artifact.fetch`, ou qui interdit les domaines en
dehors des siens, refuse la page sans demander.

Au-dessus de la page, **Cette page peut lire depuis :** liste les domaines
que vos règles lui autorisent et ceux que vous avez autorisés cette fois ;
la croix à côté d'un domaine le révoque (pour une règle, le domaine en
sort, comme dans Réglages › Permissions), et la page redemande la fois
suivante.

Une adresse `http` n'est pas chiffrée : ce que la page lit ainsi peut être
vu sur le réseau. Aucun identifiant ne voyage avec.

## Relire une page

Une page créée dans une conversation qui avait lu du
[contenu externe](external-content.md) peut porter ce contenu. Quand une
conversation relit une telle page, que l'assistante la lise dans vos
dossiers ou que vous la joigniez à un message, cette conversation est donc
traitée à son tour comme ayant lu du contenu externe. Il en va de même
d'une page **modifiée en dehors de Kleia** depuis que l'assistante l'a
écrite en dernier : Kleia ne peut plus dire d'où vient son contenu. Une page
créée dans une conversation sans contenu externe, inchangée depuis, se lit
comme n'importe lequel de vos fichiers.

Cela vaut quels que soient vos choix dans **Réglages › Contamination** :
aucune source désactivée et aucun outil en exception ne l'épargne. Une page
garde la marque quand une conversation sans contenu externe la modifie, et
rien ne permet de marquer une page comme fiable.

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
avec le motif `artifact.create`. Modifier un artefact est automatique aussi,
avec le motif `artifact.update` : cela ne réécrit qu'un fichier que Kleia a
écrit, et demande d'abord quand vous l'avez modifié.
Une page qui lit des données est automatique aussi, avec le motif
`artifact.fetch` : la question de la visionneuse est votre accord, jamais
redemandé dans la conversation. Ses **Domaines** sont ceux que « ne plus
demander » a enregistrés ; interdit, toute page est refusée.

## Une page avec du script, depuis une conversation avec du contenu externe

Une conversation qui a lu du [contenu externe](external-content.md) a pu
être orientée vers l'écriture d'une page dont le script nuit une fois la
page ouverte. Quand une telle conversation écrit, ou modifie, une page qui contient du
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
