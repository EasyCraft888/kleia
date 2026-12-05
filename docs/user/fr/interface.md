# La fenêtre

La fenêtre de Kleia a trois colonnes.

- **La barre latérale**, à gauche : la cloche de notifications, le bouton pour
  démarrer une nouvelle conversation, le champ de recherche, vos
  conversations, les modules (Tâches, Notes, Emails, Fichiers, Recherche web),
  et en bas Coûts, Réglages et Aide.
- **La conversation**, au centre : ce que vous écrivez à l'assistante et ses
  réponses.
- **Le panneau latéral**, à droite : le module (par exemple vos
  [tâches](tasks.md#le-panneau-des-taches) ou vos
  [notes](notes.md#le-panneau-des-notes)), l'aide que vous avez ouverte, ou
  les réglages de la conversation ouverte (voir
  [Réglages de la conversation](conversation.md)).
  Faites glisser son bord gauche pour le redimensionner ; fermez-le avec la
  croix de son en-tête et rouvrez-le avec le bouton « Panneau latéral » de
  l'en-tête de la conversation. Il ne recouvre jamais la conversation.

La fenêtre suit le thème clair ou sombre de votre système, et sa langue (voir
[Configuration](configuration.md#langue-de-l-interface)).

## Conversations

La barre latérale liste vos conversations : **Épinglées** d'abord, puis
**Récentes**, avec l'heure du dernier message (ou le jour : hier, lun…). La
conversation ouverte est mise en évidence.

- **Nouvelle conversation** : le bouton **+** en haut de la barre latérale.
  Tant que la conversation ouverte est encore vide, **+** la garde au lieu
  d'en ajouter une autre vide.
- **Recherche** : cliquez sur « Rechercher » ou appuyez sur ⌘K (Ctrl+K) et
  saisissez votre recherche ; les titres et les messages sont parcourus.
  Choisissez un résultat pour l'ouvrir.
- **Titre** : une nouvelle conversation porte la première ligne de votre
  premier message. Avec **Donner un titre à mes conversations** activé
  ([modèle léger](configuration.md#modele-leger)), le modèle léger lui donne
  un titre court, dans la langue de votre message, une fois la première
  réponse arrivée. Un titre choisi avec **Renommer** n'est jamais remplacé.
- **Épingler, renommer, supprimer** : survolez une conversation et ouvrez son
  menu **…**. **Supprimer** demande votre confirmation, puis supprime
  définitivement la conversation, ses messages et ses pièces jointes. Si une
  réponse est encore en cours d'écriture, elle est d'abord arrêtée. Supprimer
  la conversation ouverte vous ramène à une discussion vide.
- **Exporter**, dans le même menu **…** : enregistre toute la conversation
  dans un fichier Markdown, à l'endroit que vous choisissez dans la fenêtre
  d'enregistrement. Elle s'ouvre dans votre premier dossier autorisé, avec le
  titre comme nom de fichier, et le fichier doit rester dans vos dossiers
  autorisés (voir [Fichiers](files.md)). Le fichier a un titre
  **Utilisateur** ou **Assistante** par tour, le texte des messages, une ligne
  par action de l'assistante, les pièces jointes par leur nom, et une ligne
  pour une réponse qui a échoué. Choisir l'endroit vaut accord : Kleia ne
  demande pas une seconde fois, mais l'export reste refusé si vos règles
  d'autorisation interdisent d'écrire des fichiers, et il est inscrit au
  journal comme votre propre action. Une conversation incognito peut aussi
  être exportée : le fichier enregistré est à vous.
- **Dupliquer à partir d'ici**, sous une réponse de l'assistante : fait une
  copie de la conversation pour essayer une autre direction (voir
  [Dupliquer une conversation](#dupliquer-une-conversation)).
- Une icône de bouclier à côté d'un titre signifie que la conversation contient
  du contenu externe (voir [Contenu externe](external-content.md)).

Si la création, l'épinglage, le renommage ou la suppression d'une conversation
échoue, un message en bas à droite en donne la raison.

## Écrire à l'assistante

Écrivez dans le champ en bas de la conversation et appuyez sur Entrée
(Maj+Entrée pour un retour à la ligne). Si aucune conversation n'est ouverte,
une est créée ; son titre est la première ligne de votre message. La réponse
s'affiche au fur et à mesure qu'elle est écrite.

- **Suggestion du prochain message** : avec **Suggérer mon prochain message**
  activé ([modèle léger](configuration.md#modele-leger)), une fois une réponse
  terminée, le champ vide peut afficher en gris le message que vous allez
  sans doute écrire, avec l'indication **Tab**. Appuyez sur Tab pour le saisir
  (Annuler le retire), modifiez-le si besoin, puis appuyez sur Entrée pour
  l'envoyer : il n'est jamais envoyé tout seul. Le premier caractère que vous
  tapez le masque jusqu'à la réponse suivante.

Pour joindre des fichiers, cliquez sur le bouton trombone (**Joindre des
fichiers**) sous le champ, ou atteignez-le avec Tab et appuyez sur Entrée : la
boîte de dialogue de fichiers de votre système s'ouvre, et vous pouvez choisir
plusieurs fichiers à la fois. Chaque fichier apparaît au-dessus du champ sous
forme de pastille, avec une vignette pour une image ou une icône pour son type,
son nom et sa taille. Une pastille affiche un indicateur de chargement pendant
que Kleia copie le fichier. Un fichier que Kleia refuse (un type non pris en
charge, un fichier au-delà d'une limite, trop de fichiers pour un seul
message : voir
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes))
indique pourquoi sur sa propre pastille ; les autres fichiers restent joints.
**Retirer** (la croix d'une pastille) enlève un fichier du message avant que
vous l'envoyiez.

Vous pouvez aussi faire glisser des fichiers depuis le Finder, l'Explorateur ou
votre gestionnaire de fichiers vers la fenêtre de Kleia pendant qu'une
conversation est affichée : un cadre en pointillés indique **Déposez les
fichiers pour les joindre** au-dessus de la conversation, et les fichiers que
vous déposez rejoignent le champ sous forme de pastilles, exactement comme si
vous les aviez choisis, avec les mêmes limites et les mêmes refus. Un dossier
est refusé avec un message ; déposez plutôt les fichiers qu'il contient.
Déposer n'envoie jamais rien, même pendant que l'assistante répond : les
fichiers attendent dans le champ jusqu'à ce que vous envoyiez votre prochain
message. Dans une conversation vide, la conversation est créée à l'envoi. Faire
glisser du texte ou un lien à l'intérieur de Kleia n'affiche aucun cadre, et
déposer des fichiers sur un autre écran, comme les réglages, ne fait rien.

Vous pouvez aussi coller dans le champ (Cmd+V sur macOS, Ctrl+V ailleurs, ou
**Coller** dans le menu Édition) :

- une image du presse-papiers, une capture d'écran par exemple, est jointe sous
  forme de PNG nommé d'après l'heure à laquelle vous collez, « Image collée
  14:05.png » ; plusieurs images collées en même temps sont numérotées, « Image
  collée 14:05 (2).png » ;
- les fichiers que vous avez copiés dans le Finder, l'Explorateur ou votre
  gestionnaire de fichiers sont joints sous leurs noms, avec les mêmes limites
  et les mêmes refus que les fichiers que vous choisissez ;
- un texte de plus de 5 000 caractères (le réglage `paste_text_chars` des
  [Limites des pièces jointes](configuration.md#limites-des-pieces-jointes))
  est joint sous forme du fichier texte « Texte collé.txt » au lieu de remplir
  le champ. Sa pastille a un bouton **Coller comme texte** qui retire le
  fichier et saisit le texte dans le champ, là où se trouvait le curseur (à la
  fin si vous ne l'avez jamais placé). Un texte plus court se colle dans le
  champ comme d'habitude.

Quand vous collez une image avec du texte, l'image est jointe et le texte suit
la même règle. Les cellules copiées depuis un tableur, ou le texte copié depuis
un document (Numbers, Excel, Word, Pages…), se collent sous forme de texte,
sans l'image d'eux-mêmes que ces applications ajoutent. Les fichiers collés
affichent immédiatement un indicateur de chargement et **Envoyer** les attend ;
un fichier au-delà de la limite par fichier est refusé sans être lu. Le texte
que Kleia saisit pour vous (le texte à côté d'une image collée, **Coller comme
texte**) peut être annulé avec Cmd+Z (Ctrl+Z). Deux fichiers d'un même message
ne portent jamais le même nom : un second texte collé s'appelle « Texte collé
(2).txt ». Kleia ne lit le presse-papiers que lorsque vous collez : elle ne le
consulte jamais d'elle-même.

Kleia accepte les images PNG, JPEG, WebP et GIF (seule la première image d'un
GIF animé est envoyée). Sur macOS, une photo HEIC ou HEIF (une photo d'iPhone,
par exemple) est convertie en JPEG quand vous la joignez, et nommée avec
`.jpg` ; sur les autres systèmes, elle est refusée. Une image si grande que
Kleia ne peut pas l'ouvrir en toute sécurité (plus de 40 millions de pixels)
est refusée quand vous la joignez. Avant qu'une image parte vers le modèle,
Kleia la remet à l'endroit, la réduit à la taille que le modèle accepte, et
supprime ses métadonnées (le lieu de la prise de vue, l'appareil) : le modèle
ne les reçoit jamais, et le fichier que vous avez joint reste tel qu'il était.
Le modèle voit chaque image après son nom de fichier, ce qui vous permet de
parler de « vacances.jpg ». Un message qui contient plus d'images que le modèle
n'en accepte à la fois, ou des images trop volumineuses ensemble, est refusé, et
rien n'est envoyé. Quand une longue conversation contient plus d'images que le
modèle n'en accepte dans une requête, les plus anciennes lui parviennent
sous forme de nom de fichier seulement, et un avis dans le fil indique
lesquelles.

Kleia accepte aussi les fichiers de texte, de code et de données : texte brut,
Markdown, code source, CSV et TSV, JSON, YAML, XML, HTML (envoyé sous forme de
source, jamais affiché comme une page) et journaux, y compris colorés, en
UTF-8, UTF-16 ou Windows-1252. Tous les modèles les lisent, y compris les
modèles locaux : le modèle reçoit le contenu du fichier, marqué de son nom.
Leur pastille et leur carte affichent leur nombre de lignes. Un fichier qui
contient des données binaires au lieu de texte est refusé quand vous le
joignez.

Kleia accepte aussi les documents PDF. Leur pastille et leur carte affichent
leur nombre de pages. Un modèle qui lit lui-même les PDF (Claude, et les
modèles d'autres fournisseurs qui indiquent le faire, voir
[Images et documents PDF lus par un modèle](configuration.md#images-et-documents-pdf-lus-par-un-modele))
reçoit le document. Tout autre modèle, y compris les modèles locaux, reçoit son
texte, lu par la boîte à outils Kleia (voir
[Documents](documents.md)), page par page, chaque page étant marquée de son
numéro ; une page sans texte (une page numérisée) est marquée
comme telle. Un PDF constitué uniquement de pages numérisées n'a aucun texte à
extraire : sa pastille avertit « Ce PDF ne contient pas de texte
sélectionnable » tant que le modèle choisi ne lit pas les PDF, et **Envoyer**
reste désactivé jusqu'à ce que vous le retiriez ou choisissiez un modèle qui
lit les PDF (la lecture du texte des numérisations est prévue). Un PDF protégé
par un mot de passe est refusé quand vous le joignez, de même qu'un PDF de plus
de pages que la limite des
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes).
Quand une conversation contient plus de pages PDF que le modèle n'en lit dans
une requête, les PDF les plus anciens lui parviennent sous forme de texte
extrait, et un avis dans le fil indique lesquels.

Kleia accepte aussi les documents bureautiques : Word (.docx), Excel (.xlsx),
PowerPoint (.pptx) et leurs équivalents OpenDocument (.odt, .ods, .odp). Aucune
suite bureautique n'est nécessaire : la boîte à outils Kleia (voir
[Documents](documents.md)) en lit le texte, et tous les modèles, y compris les
modèles locaux, le reçoivent, marqué du nom du fichier. Sans la boîte à
outils, un document Office est refusé quand vous le joignez. Un document
conserve ses titres, ses listes et ses tableaux tels que la boîte à outils
les lit.
Rien dans un document ne s'exécute jamais : les fichiers contenant des macros
(.docm, .xlsm, .pptm, et les fichiers OpenDocument contenant des macros) sont
refusés. Une feuille plus longue que la limite de lignes des
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes)
parvient au modèle tronquée, avec sa ligne d'en-tête et ses premières lignes
conservées ; la pastille et la carte l'indiquent, par exemple « Feuille
« Ventes » : le modèle en lit les 1 000 premières lignes sur 5 000 ».
Les anciens formats (.doc, .xls, .ppt) sont refusés quand vous les joignez :
ouvrez le fichier dans son application, enregistrez-le en .docx, .xlsx ou
.pptx, et joignez la nouvelle copie. Il en va de même d'un document protégé par
un mot de passe, ou que Kleia ne peut pas lire.

Kleia accepte aussi les enregistrements audio et les vidéos : MP3, M4A, WAV,
OGG, FLAC, WebM, MP4 et MOV. Aucun modèle ne reçoit le son : le fournisseur
de transcription que vous avez choisi, la boîte à outils Kleia ou un tiers, le
transcrit (voir [Transcription](configuration.md#transcription)), et le
modèle reçoit la transcription, marquée
du nom du fichier, une ligne par séquence de parole, chacune précédée de son
horodatage (« [00:02:05] Commençons »). D'une vidéo, seul le son est transcrit.
La transcription démarre dès que vous joignez le fichier : sa pastille affiche
sa progression (« Transcription… 40 % ») et un bouton **Annuler**, puis la
durée du fichier (« 3:05 ») une fois terminée. **Envoyer** attend que chaque
enregistrement et chaque vidéo soit transcrit, ou retiré. Une transcription qui
s'arrête garde sa pastille, avec la raison : un fichier plus long que la limite
de durée des
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes) (60
minutes par défaut), un fichier dont le son ne peut pas être lu (un fichier
endommagé, une vidéo sans son), une langue que le fournisseur ne connaît pas.
Sans fournisseur de transcription choisi, la pastille indique « Aucun
fournisseur de transcription n'est choisi. Choisissez-en un dans Réglages ›
Transcription. » **Réessayer** est là quand un nouvel essai peut aider :
après **Annuler**, quand la transcription n'a pas pu s'exécuter, ou une fois
un fournisseur choisi (voir [Transcription](configuration.md#transcription)).
La transcription est conservée avec la conversation : la
rouvrir, ou joindre de nouveau le même fichier, ne la retranscrit jamais. La
carte d'un enregistrement ou d'une vidéo envoyé affiche sa durée et un bouton
**Afficher la transcription**, qui ouvre la transcription, ligne par ligne, en
lecture seule. Une transcription est un texte comme les autres : trop longue
pour être envoyée en entier, vous choisissez ce qu'il faut envoyer, comme
ci-dessous.

Un fichier texte trop long pour être envoyé en entier (au-delà de la limite de
texte des
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes), ou
au-delà de ce que le modèle choisi peut lire à la fois), le texte d'un PDF trop
long pour un modèle qui ne lit pas les PDF, ou le texte d'un document
bureautique trop long, indique « Trop long pour être envoyé en entier » sur sa
pastille, et **Envoyer** attend que vous choisissiez, avec les boutons de la
pastille :

- **Envoyer tronqué** envoie le début du fichier, coupé à la fin d'une ligne,
  et le modèle est informé que le reste manque. La pastille, puis la carte du
  message envoyé, l'indiquent, par exemple « Tronqué à 2 000 lignes ».
- **Résumer** fait résumer le fichier, partie par partie, par votre modèle
  local quand il y en a un de configuré, sinon par le modèle choisi. La
  pastille affiche d'abord une estimation : le modèle et son fournisseur,
  environ combien de tokens en entrée, et le coût pour un modèle payant (« coût
  inconnu » pour un modèle absent de la grille tarifaire) ; choisissez de
  nouveau **Résumer** pour confirmer, ou **Retour**. Si votre modèle local
  échoue, la pastille propose **Résumer avec** le modèle de la conversation,
  avec sa propre estimation à confirmer : Kleia ne change jamais de modèle sans
  vous demander. Pendant que le résumé est en cours, la pastille affiche sa
  progression (« Résumé en cours… 3/8 ») et un bouton **Annuler**. Une fois
  terminé, la pastille indique « Résumé » ; le modèle reçoit le résumé, marqué
  comme tel, et la carte du message envoyé indique « Résumé ». Le résumé est
  conservé avec la conversation : la rouvrir, ou joindre de nouveau le même
  fichier, ne le résume jamais de nouveau. Un résumé encore en cours quand vous
  retirez le fichier ou ouvrez une autre conversation est annulé. Son coût
  apparaît dans [Coûts](#couts) comme n'importe quelle autre requête.
- **Retirer** enlève le fichier du message.

Vous pouvez envoyer des pièces jointes sans aucun texte. Envoyer vide les
pastilles ; si le message ne peut pas être envoyé, elles restent, pour que vous
puissiez réessayer ou les retirer. Les pièces jointes appartiennent à la
conversation dans laquelle vous écrivez : ouvrir une autre conversation ou les
réglages les retire. Une pastille peut vous avertir à la place : « Ce modèle ne
lit pas les images » quand le modèle choisi ne voit pas les images, ou « Ce PDF
ne contient pas de texte sélectionnable » pour un PDF numérisé et un modèle qui
ne lit que le texte des PDF. **Envoyer** reste désactivé jusqu'à ce que vous
retiriez ce fichier ou choisissiez un autre modèle.

Avant d'envoyer, Kleia estime ce que pèsera le message avec le modèle choisi.
Chaque pastille affiche les tokens de son fichier, par exemple « ≈ 1 200
tokens », et la barre sous le champ affiche le total du message, avec son coût
estimé pour un modèle payant : « ≈ 3 400 tokens · ≈ 0,01 $ » (« < 0,01 $ » en
dessous d'un centime). L'estimation suit le message au fur et à mesure que vous
l'écrivez, les fichiers que vous joignez ou retirez, votre choix sur un fichier
trop long pour être envoyé en entier, et le modèle que vous choisissez. Elle
est approximative : une image compte selon la règle du fournisseur du modèle
sur sa taille une fois réduite pour le modèle, un texte ou le texte d'un
document selon sa longueur (ou la longueur de son résumé ou de la partie
envoyée), un PDF que le modèle lit lui-même selon ses pages. Le coût est le
coût en entrée de ce seul message : la conversation envoyée avec lui et la
réponse sont facturées aussi. Un modèle local, ou un modèle absent de la grille
tarifaire, n'affiche aucun coût. La consommation sous chaque réponse donne
toujours les décomptes réels du fournisseur. Quand le message et la
conversation risquent de ne pas tenir dans ce que le modèle peut lire à la fois
(sa fenêtre de contexte), un avertissement indique « Ce message risque de
dépasser la fenêtre de contexte du modèle » ; vous pouvez tout de même
l'envoyer.

Une fois envoyé, un message affiche ses pièces jointes au-dessus de son texte.
Les images apparaissent sous forme de vignettes : cliquez sur l'une (ou
atteignez-la avec Tab et appuyez sur Entrée) pour voir l'image entière, avec
son nom ; **Image précédente** et **Image suivante**, ou les flèches gauche et
droite, parcourent les images du même message, et Échap ferme la vue sans
arrêter l'assistante. Les autres fichiers apparaissent sous forme de cartes,
avec l'icône de leur type, leur nom, leur taille, et leur nombre de pages, de
lignes ou leur durée quand Kleia les connaît. Un fichier Markdown (`.md`)
propose aussi **Lire**, qui l'affiche mis en forme dans Kleia par le
[lecteur](reading.md), avec **Source** pour voir son texte tel quel.
**Ouvrir** ouvre une copie du
fichier, sous son nom d'origine, dans l'application que votre système utilise
pour ce type de fichier ; les copies sont supprimées quand vous quittez Kleia.
Quand le nom d'un fichier ne correspond pas à son contenu (un fichier texte
nommé `run.command`, par exemple), Kleia ajoute la bonne extension
(`run.command.txt`), si bien qu'ouvrir un fichier ne l'exécute jamais comme un
programme. **Enregistrer sous…** demande où enregistrer le fichier, avec son
nom d'origine proposé ; Kleia n'enregistre jamais dans ses propres dossiers.
Les pièces jointes sont affichées de nouveau quand vous rouvrez la
conversation ; celle dont Kleia n'a plus le fichier indique « Fichier
indisponible », et ne peut être ni ouverte ni enregistrée.

Pendant que l'assistante travaille, la barre sous le champ affiche son étape
en cours (par exemple « Étape 2 · Lecture du fichier » pendant un outil,
« Étape 3 · rédaction » pendant qu'elle écrit) et un bouton **Arrêter** :
cliquez dessus ou appuyez sur Échap pour arrêter immédiatement. Les étapes
déjà faites sont conservées, pas une réponse coupée en pleine phrase (voir
[Quand une réponse échoue](#quand-une-reponse-echoue)). Tant qu'elle n'a pas
commencé à écrire, la réponse affiche une étoile qui pulse et un mot qui
change toutes les quelques secondes (« Réflexion… », « Analyse… », « Cogitation… »).

Pendant que la réponse s'écrit, le fil la suit tant que vous restez en bas.
Remontez pour lire et il reste où vous êtes, avec un bouton **Nouveaux
messages** qui vous ramène en bas.

Vous pouvez dicter au lieu de taper : cliquez sur le bouton microphone
(**Dicter**) sous le champ, à côté du trombone. La zone de saisie affiche
« Enregistrement » et le temps écoulé, par exemple « 0:07 », avec son propre
bouton **Arrêter** (**Arrêter la dictée**, distinct de celui de l'assistante).
Cliquez sur **Arrêter** : Kleia transcrit ce que vous avez dit, selon le même
choix que les enregistrements que vous joignez, et le saisit dans le champ là où se trouvait le curseur, à la place du
texte que vous aviez sélectionné, après une espace si nécessaire. Rien n'est
envoyé : relisez, modifiez, puis envoyez comme n'importe quel message, ou
annulez avec Cmd+Z (Ctrl+Z). Appuyez sur Échap pour annuler une dictée, pendant
que vous parlez ou pendant que Kleia la transcrit : rien n'est saisi, et
l'assistante continue de répondre ; un second Échap arrête l'assistante. Vous
pouvez dicter pendant que l'assistante répond, une dictée à la fois. Une dictée
dure au plus autant qu'un enregistrement peut durer (`max_audio_minutes`, 60
minutes par défaut, voir
[Limites des pièces jointes](configuration.md#limites-des-pieces-jointes)) :
à la limite, l'enregistrement s'arrête de lui-même, est transcrit, et la zone
de saisie indique « Dictée arrêtée à la limite de 60 minutes ». Quand rien n'a
été dit, la zone de saisie indique « Aucune parole n'a été entendue » et ne
saisit rien. Ouvrir une autre conversation annule une dictée.
L'enregistrement est supprimé une fois transcrit, et ne quitte votre
ordinateur que pour un fournisseur de transcription que vous avez choisi et
accepté ; Kleia n'utilise le microphone que pendant que vous dictez.

La première fois, votre système demande si Kleia peut utiliser le microphone.
Si vous avez refusé, la zone de saisie indique où l'autoriser : sur macOS, dans
Réglages Système → Confidentialité et sécurité → Micro, activez Kleia ; sur
Windows, dans Paramètres → Confidentialité et sécurité → Microphone, autorisez
les applications de bureau à l'utiliser ; sur Linux, dans les réglages de son
ou de confidentialité de votre bureau. Cliquez ensuite de nouveau sur
**Dicter**. Sans microphone, ou avec un microphone qu'une autre application
utilise, la zone de saisie le dit. Sans fournisseur de transcription choisi,
la zone de saisie le dit dès que vous cliquez sur **Dicter**, en renvoyant à
**Réglages › Transcription**, et rien n'est enregistré (voir
[Transcription](configuration.md#transcription)).

### Quand une réponse échoue

Une réponse peut échouer : le fournisseur du modèle renvoie une erreur, vous
arrêtez l'assistante, ou elle atteint sa limite d'étapes sans réponse finale.
La réponse affiche alors pourquoi en dessous, par exemple « Le fournisseur du
modèle a renvoyé une erreur. », ou « Arrêté. » si vous l'avez arrêtée. Ce
message est enregistré avec la conversation : vous le retrouvez en la
rouvrant.

Quand le fournisseur du modèle échoue, le message le nomme avec la cause,
et dit quoi faire :

| Cause | Quoi faire |
| --- | --- |
| Le fournisseur a refusé la clé d'API, ou aucune clé n'est enregistrée | **Ouvrir Réglages › Fournisseurs et modèles** et enregistrer une clé valide. Pas de **Réessayer** : l'échec serait le même. |
| Le fournisseur ne connaît pas le modèle, ou son adresse est fausse | **Ouvrir Réglages › Fournisseurs et modèles** et vérifier le modèle et l'adresse. Pas de **Réessayer**. |
| Le fournisseur est injoignable | Vérifiez votre connexion, ou lancez le serveur local (LM Studio, Ollama), puis **Réessayer**. |
| Le fournisseur n'a pas répondu à temps | Vérifiez votre connexion, ou que son serveur tourne, puis **Réessayer**. |
| Le fournisseur limite les requêtes | Attendez le temps qu'il a demandé, s'il l'a dit, puis **Réessayer**. |
| La conversation est trop longue pour le modèle | Retirez des pièces jointes, commencez une nouvelle conversation ou choisissez un modèle au contexte plus grand. |

Toute autre erreur du fournisseur affiche « Le fournisseur du modèle a
renvoyé une erreur. » et propose **Réessayer**.

Kleia abandonne un fournisseur auquel il ne peut se connecter à temps (dix
secondes pour le joindre, dix de plus pour sécuriser la connexion), ou qui
n'envoie rien pendant deux minutes, avant son premier mot comme entre deux
morceaux de la réponse : la réponse indique alors que le fournisseur « n'a pas
répondu à temps » et propose **Réessayer**. Une longue réponse qui continue
d'arriver n'est jamais coupée. Un modèle local qui se charge pour la
première fois peut dépasser ce délai : **Réessayez** une fois qu'il est
chargé.

Sous la dernière réponse, un bouton la reprend là où elle s'est arrêtée :

- **Réessayer**, après une erreur ou un arrêt (sauf une clé refusée ou un
  modèle inconnu, voir plus haut) ;
- **Continuer**, après la limite d'étapes (« L'assistant s'est arrêté
  après 20 étapes sans réponse finale. ») : l'assistante dispose d'une
  nouvelle série d'étapes, en plus de ce qu'elle a déjà fait.

La reprise conserve les étapes déjà faites : un outil qui a déjà tourné, un
fichier déjà lu ou un email déjà envoyé, n'est pas relancé, et son résultat
reste dans la conversation. Le texte que l'assistante écrivait au moment de
l'échec est abandonné : seule la partie coupée est réécrite, les étapes
déjà faites restent. Kleia ne réessaie jamais d'elle-même. Une réponse
échouée plus ancienne, suivie d'un autre message, reste affichée avec son
erreur, sans rien à reprendre.

### Modifier un message

Pour corriger un message envoyé, cliquez sur **Modifier** (le crayon) sous
celui-ci. Le message devient un éditeur qui contient son texte : changez-le,
puis appuyez sur **Entrée** ou cliquez sur **Envoyer**. **Maj+Entrée** passe à
la ligne ; **Échap** ou **Annuler** ferme l'éditeur et garde le message tel
qu'il était.

L'envoi de la modification retire tout ce qui suivait le message, remplace son
texte et l'assistante répond à nouveau, à partir de ce point : le modèle lit la
conversation jusqu'au message modifié, jamais ce qui a été retiré. Seul le
texte change : les pièces jointes du message restent telles quelles. Un skill
choisi avec `/` pour le message n'est pas réutilisé : choisissez-le dans un
nouveau message si vous en avez besoin. Vous pouvez modifier n'importe lequel
de vos messages, un plus ancien ou celui dont la réponse a échoué.

Les actions déjà faites par l'assistante ne sont pas annulées : un fichier
écrit, un email envoyé ou un outil qui a tourné restent tels quels. Quand des
appels d'outils suivent le message, l'éditeur le signale. L'écran **Coûts**
garde le coût des réponses remplacées, et un bandeau **Contenu externe** reste,
même quand le contenu qui l'a apporté est retiré.

**Modifier** n'est pas proposé pendant que l'assistante travaille :
arrêtez-la d'abord, ou attendez sa réponse.

### Dupliquer une conversation

Pour essayer une autre direction sans perdre la conversation telle qu'elle
est, cliquez sur **Dupliquer à partir d'ici** (l'icône de branche) sous une
réponse de l'assistante. Il n'est proposé que sur une réponse terminée : pas
sur vos messages, ni sur une réponse qui a échoué ou s'est arrêtée sur un
outil, ni pendant que cette réponse s'écrit.

Kleia fait une copie de la conversation jusqu'à cette réponse, titrée d'après
l'originale, « Voyage (copie) » pour « Voyage », et l'ouvre aussitôt. La copie
contient les messages jusque-là et garde le modèle, les règles de permission
de la conversation, ses instructions, son périmètre de recherche et son état
incognito : continuez-la comme l'originale, qui reste telle quelle.

- Le bandeau **Contenu externe** s'affiche dans la copie dès que l'originale
  l'a, même si vous dupliquez d'avant le contenu qui l'a apporté.
- Les autorisations données « pour cette session » sont redemandées dans la
  copie.
- Le brouillon de travail de la copie commence vide.
- Les fichiers écrits par l'assistante et vos pièces jointes sont partagés
  avec l'originale, pas dupliqués : supprimer l'originale les garde pour la
  copie. Modifier une page partagée dans une conversation la modifie dans
  l'autre.
- La copie d'une conversation incognito est incognito elle aussi, et elle est
  gardée ou effacée comme son originale : avec l'interrupteur **Historique**
  activé, elle disparaît quand vous désactivez l'incognito.

## Notifications

La cloche en haut de la barre latérale indique combien d'actions attendent votre
validation. Cliquez dessus pour ouvrir le centre de notifications : les
validations en attente (**Examiner** ouvre la conversation), les alertes de
budget (**Voir les coûts**), et les autres nouvelles. Filtrez sur
**Validations**, ou **Tout marquer comme lu**.

Quand Kleia est en arrière-plan, une notification système vous indique qu'une
action attend ; elle n'affiche jamais le contenu de l'action. Cliquez dessus
pour revenir à la conversation. Les notifications système peuvent être
désactivées dans la configuration (`notifications: { native: false }`).

## Bandeau de contenu externe

Quand un outil apporte du contenu externe dans une conversation (un email, une
page web), un bandeau apparaît sous l'en-tête de la conversation : dès lors,
chaque action demande votre validation. Le bandeau reste, même quand vous
rouvrez la conversation. Son lien **Sources** ouvre
[Contenu externe](external-content.md).

## Modèle et consommation

L'en-tête de la conversation affiche le modèle que la conversation utilise,
toujours avec un badge : **Distant** ou **Local · LM Studio**. **Local**
marque un modèle qui ne coûte rien (un serveur à `localhost`, ou un
fournisseur marqué `local: true`). Que votre contenu quitte ou non votre
ordinateur ne dépend pas de ce badge : cela dépend de l'adresse du
fournisseur et de sa marque `trusted` (voir
[Transcription](configuration.md#transcription)). Cliquez dessus pour choisir un autre modèle, regroupé par
fournisseur ; le message suivant l'utilise. Une nouvelle conversation démarre
avec le modèle par défaut de la [configuration](configuration.md). Si la
conversation contient des images et que vous passez à un modèle qui ne lit pas
les images, un avis dans le fil vous indique une fois que ce modèle ne reçoit
que les noms de fichier des images précédentes. Un modèle qui ne sait pas
utiliser d'outils répond sans eux : un avis dans le fil le dit (« qwen3-8b ne
sait pas utiliser d’outils : cette réponse se fait sans notes, fichiers,
e-mails ni aucune autre action. ») et propose **Ouvrir Réglages ›
Fournisseurs et modèles**, pour en choisir un autre.

Sans modèle configuré, l'en-tête affiche **Aucun modèle**, **Envoyer** reste
désactivé et la zone de saisie propose **Ouvrir Réglages › Fournisseurs et
modèles**. Un fournisseur dont le test de connexion a échoué vous laisse
envoyer : la conversation affiche alors l'erreur renvoyée par le fournisseur.

À droite, la consommation de la conversation : tokens et coût, dans la devise
de votre budget (le dollar américain par défaut). Un modèle local ne coûte
rien ; un modèle que Kleia ne sait pas tarifer (voir
[Prix des modèles](configuration.md#prix-des-modeles)) affiche « coût inconnu ».

Sous chaque réponse, une ligne discrète indique ce qu'elle a coûté : tokens en
entrée → en sortie et le montant, par exemple « 1 240 → 380 tokens · 0,02 € ».
Quand l'assistante a appelé le modèle plusieurs fois pour une réponse (pour
utiliser des outils), la ligne affiche la somme ; cliquez sur « 2 appels au
modèle » pour voir chaque appel. Les appels d'un [sous-agent](sub-agents.md)
en font partie, chacun nommé d'après le sous-agent et son modèle : « Appel 2,
sous-agent research (gpt-5) : 300 → 60 tokens · 0,01 € ». Le coût est celui
calculé au moment où la réponse a été écrite : modifier la grille tarifaire
plus tard ne le change pas. Les réponses écrites avant cette version n'affichent aucune ligne de coût.

## Coûts

**Coûts**, en bas de la barre latérale, affiche à côté le montant dépensé ce
mois-ci. Cliquez dessus (ou sur **Voir les coûts** dans une alerte de budget)
pour ouvrir les coûts dans le panneau latéral, sur le mois en cours. Les
flèches à côté du mois vont au mois précédent ou suivant ; vous ne pouvez pas
dépasser le mois en cours.

Pour le mois, le panneau affiche :

- **le total** : coût et tokens de chaque appel au modèle ;
- **le budget**, sur le mois en cours uniquement, quand il est presque atteint
  (80 % ou plus) ou dépassé, par exemple « 80 % du budget mensuel atteint —
  16,00 € sur 20,00 € ». Un mois passé n'affiche aucune ligne de budget ;
- **une barre par jour**, celle d'aujourd'hui dans la couleur d'accent ;
- **le total de chaque fournisseur** ;
- **une ligne par conversation**, la plus chère d'abord : son titre, le modèle
  qui a coûté le plus et son fournisseur, « +2 » quand elle a utilisé deux
  autres modèles, ses tokens et son coût. Une conversation qui n'existe plus est
  affichée comme « Conversation supprimée ». Les coûts affichés sous ses
  réponses s'additionnent pour donner sa ligne.

Les montants sont dans la devise de votre budget (le dollar américain par
défaut). Un appel au modèle que Kleia ne sait pas tarifer compte ses tokens
mais affiche « coût inconnu » ; le total indique alors « hors consommation au coût
inconnu (1) », avec le nombre de ces appels au modèle (une réponse qui a
utilisé des outils peut en faire plusieurs). Un mois sans aucune consommation
indique « Aucune consommation ce mois-ci ».

## Emails

**Emails**, dans la barre latérale, ouvre votre boîte de réception dans le
panneau latéral : les 50 messages les plus récents de la boîte de réception de
chaque compte activé, fusionnés du plus récent au plus ancien. Chaque message
affiche son expéditeur, son objet, sa date et son compte ; un message non lu est
marqué **Non lu**. La liste est chargée quand vous ouvrez le panneau ;
**Actualiser** la recharge.

Cliquez sur un message pour le lire : son expéditeur, ses destinataires, sa date
et son compte, ses pièces jointes (nom et taille ; elles ne sont pas
téléchargées), puis son contenu. **Retour** ramène à la liste. Lire un message
dans le panneau ne le marque jamais comme lu sur le serveur, et ne l'amène
jamais dans une conversation : pour travailler sur un email avec l'assistante,
demandez-le-lui dans une conversation.

Un email est un contenu non fiable. Sa mise en forme est affichée dans un cadre
fermé : rien de ce qu'il contient ne s'exécute, ses liens ne peuvent pas être
suivis (survolez-en un pour voir son adresse), et le contenu distant — images,
styles, pixels espions — n'est jamais chargé. Un message sans mise en forme est
affiché en texte brut.

Quand un compte ne répond pas, un bandeau le nomme et les messages des autres
comptes sont listés. Quand aucun compte ne répond, le panneau le dit ;
vérifiez votre connexion et cliquez sur **Actualiser**. Sans aucun compte
email, le panneau vous invite à en ajouter un : voir
[Comptes email](configuration.md#comptes-email).

## Agenda

**Agenda**, dans la barre latérale, ouvre votre agenda dans le panneau
latéral : les événements des sept prochains jours de toutes les sources
d’agenda activées, regroupés par jour. Voir
[Agenda](calendar.md#le-panneau-agenda).

## Contacts

**Contacts**, dans la barre latérale, ouvre vos contacts dans le panneau
latéral : les contacts de toutes les sources activées, triés par nom, avec
une recherche et un filtre par compte et par groupe. Cliquez sur un
contact pour ouvrir sa fiche. Voir
[Contacts](contacts.md#le-panneau-contacts).

## Questions de l'assistante

Quand l'assistante a besoin d'une information que vous seul avez, elle la
demande dans la conversation avec un petit formulaire, sous sa réponse, et
attend. Remplissez-le et cliquez sur **Envoyer**, ou **Refuser** ; les
erreurs sont affichées sous le champ. Arrêter l'assistante (Arrêter, Échap)
annule la question. Une question ne demande jamais un mot de passe ni une clé.

Un formulaire peut contenir du texte, des nombres, des dates, des
interrupteurs et des choix. Il peut aussi contenir des listes que vous
remplissez une entrée à la fois, des cases à cocher quand plusieurs réponses
sont possibles, et des sections titrées qui regroupent des champs liés.
L'assistante peut aussi choisir l'apparence d'un champ : une zone de texte
plus grande pour une réponse longue, toutes les options affichées d'un coup
plutôt qu'une liste, un exemple dans un champ vide, ou l'ordre des champs.

Certains formulaires répètent un groupe de champs, un par personne ou par
élément : cliquez sur **Ajouter** pour chaque nouveau, et sur l'icône de
corbeille pour en retirer un. Certains champs n'apparaissent que lorsqu'une
réponse précédente les rend utiles, comme une plaque d'immatriculation une
fois le parking demandé.

Dans une conversation avec du contenu externe, un avertissement vous rappelle
que la question peut venir de ce contenu : ne saisissez rien que vous ne
partageriez pas.

## Appels d'outils

Chaque action de l'assistante apparaît dans sa réponse sous forme de bloc,
à l'endroit où elle a eu lieu entre les textes de la réponse. Le bloc se lit
comme l'action : un verbe et ce sur quoi elle porte, par exemple « E-mail
envoyé · Devis T3 » ou « Lecture du fichier · notes/q3.md » (avec
« research → Envoi de l’e-mail » quand un sous-agent l'appelle), puis son
statut et le temps qu'elle a pris. Ce sur quoi elle porte vient de la
demande de l'assistante, affiché en texte brut et coupé après 80 caractères.

Une action refusée ou en échec garde le verbe de ce qu'elle allait faire et
le dit : « Envoi de l’e-mail · Devis T3 — refusé ». Un outil que Kleia ne
connaît pas lui-même, d'un [serveur MCP](mcp.md) par exemple, se
lit par son nom : « Outil utilisé : github.search_issues ».

| Statut | Signification |
| --- | --- |
| En cours | l'outil travaille (son temps est décompté en direct) |
| En attente de validation | l'action attend votre réponse (voir [Valider les actions](validation.md)) |
| Réussi | l'outil s'est exécuté |
| Refusé | vous avez refusé l'action, ou vos réglages l'interdisent |
| Erreur | l'outil a échoué ; ouvrez le bloc pour voir pourquoi |
| Arrêté | un sous-agent a été arrêté avant d'avoir fini ; ouvrez le bloc pour voir pourquoi |

Cliquez sur un bloc terminé pour voir l'outil exécuté (`email.send`), ses
arguments tels que l'assistante les a envoyés, et son résultat.

Le bloc d'un [sous-agent](sub-agents.md) (`core.delegate`) reste **En
cours** tant que le sous-agent travaille, même quand l'assistante est passée
à la suite ; ses validations s'y affichent, et sa fin s'y inscrit quand elle
arrive. Un sous-agent qui travaille encore à la fin de la réponse indique
« Arrêté : la réponse s'est terminée ». Tant qu'il travaille, le bloc
montre aussi le nom du sous-agent, son modèle, son étape (l'outil qu'il
exécute, « Réflexion » ou « En attente de votre confirmation ») et un bouton
**Annuler** qui annule ce seul sous-agent ; il indique alors « Annulé par
vous » (voir [Sous-agents](sub-agents.md#suivre-et-annuler-un-sous-agent)). Quand l'assistante attend ses
sous-agents, une simple ligne le dit : « En attente de minutes et budget ».

### Réponses seules

Le bouton **Afficher les étapes** de l'en-tête de la conversation (l'icône
de liste) masque les blocs d'outils, les attentes, l'indicateur d'étape et la
ligne de consommation : la conversation n'affiche plus que vos messages et
les réponses de l'assistante. Les fichiers que l'assistante a produits
restent : leur [carte](artifacts.md#la-carte), ou la ligne d'une page qu'elle
a modifiée, s'affiche sous la réponse, même quand le tour n'a pas de texte.
Cliquez à nouveau pour revoir les étapes. Seul
l'affichage change : l'assistante fait le même travail, et les actions
demandent toujours votre validation. Kleia retient ce choix.

### Le brouillon de travail

Sur une tâche longue, l'assistante garde ses notes de travail dans le
brouillon de la conversation : son plan, où elle en est (« 3/10 e-mails
traités »), les décisions prises. Elle n'a ainsi pas à les répéter dans ses
réponses. Le brouillon apparaît sous forme de bloc `scratchpad.write` ou
`scratchpad.read` replié. Ouvrez le bloc pour le lire.

- Chaque conversation a son propre brouillon. Il est supprimé avec la
  conversation.
- Ce n'est pas une note, et aucune recherche ne le trouve.
- Une conversation incognito ne garde son brouillon qu'en mémoire.
- Pour le conserver, cliquez sur **Enregistrer comme note** sous le bloc :
  une note est créée avec son texte et s'ouvre dans le panneau latéral.

## Clavier

Chaque contrôle peut être atteint avec Tab et activé avec Entrée ou Espace. Le
contrôle ayant le focus est entouré de la couleur d'accent. Le bord du panneau
latéral peut être déplacé avec les flèches une fois qu'il a le focus.
