# Recherche sémantique

Avec la recherche sémantique, l'assistante cherche dans vos propres notes et
documents par le sens, et pas seulement par mot-clé : demander « qu'avons-nous
décidé sur le budget ? » retrouve le paragraphe sur « les chiffres du
trimestre », en français comme en anglais. Vous choisissez ce qui est indexé ;
rien d'autre n'est jamais lu.

## Choisir ce qui est indexé

Ouvrez **Réglages › Recherche sémantique**. Ce que vous indexez est regroupé
en **périmètres de recherche** : un périmètre a un nom et contient des
fichiers, des dossiers, vos notes, vos conversations passées et votre
mémoire. Kleia commence avec un périmètre, **Default**, celui où cherche
l'assistante.

Dans un périmètre, cliquez sur **Ajouter des fichiers ou des dossiers** et
choisissez un ou plusieurs fichiers et dossiers dans la fenêtre qui s'ouvre.
Kleia les indexe en arrière-plan ; chacun indique combien de fichiers et de
passages il contient, ou **Introuvable** quand il n'existe plus.

Les fichiers en texte brut sont lus jusqu'à 2 Mo chacun :

- texte et balisage : `.md`, `.markdown`, `.txt`, `.text`, `.rst`, `.adoc`,
  `.org`, `.tex`, `.log` ;
- données et configuration : `.csv`, `.tsv`, `.json`, `.jsonl`, `.yaml`,
  `.yml`, `.toml`, `.xml`, `.ini`, `.cfg`, `.conf` ;
- code source : `.go`, `.py`, `.js`, `.ts`, `.java`, `.c`, `.cpp`, `.rs`,
  `.sh`, `.sql` et les autres langages courants.

Un fichier qui n'est pas du texte (pas en UTF-8) est ignoré, quel que soit
son nom. Les pages HTML ne sont pas indexées, pas plus que les fichiers
`.env` et les clés, ni aucun autre type de fichier. Dans un dossier, les
dossiers cachés (`.git`…) et les dossiers propres à Kleia sont ignorés.

Kleia remarque une modification en quelques minutes et n'indexe que les
fichiers dont le contenu a changé. L'indexation reprend là où elle s'était
arrêtée après un redémarrage.

### Documents PDF et Office

Les documents PDF, Word, Excel et PowerPoint (`.pdf`, `.docx`, `.xlsx`,
`.pptx`) sont indexés aussi, de même que leurs équivalents LibreOffice
(OpenDocument) : textes, classeurs et présentations (`.odt`, `.ods`,
`.odp`), lus et limités comme les documents Office. Les anciens formats
Office (`.doc`, `.xls`, `.ppt`) ne le sont pas : enregistrez-les à nouveau
au format récent.

Kleia n'a pas de lecteur de documents à elle : elle lit le texte d'un
document par les modules choisis dans **Réglages › Documents**, comme pour
un document joint (voir [Documents](documents.md)). Un document qu'aucun
module ne lit n'est pas indexé. Un module situé sur un autre ordinateur ne
reçoit un document que si vous lui avez donné votre accord dans
**Réglages › Documents** : le même accord que pour les pièces jointes, qui
précise que les documents de vos dossiers indexés sont envoyés aussi. Sans
lui, Kleia essaie le module suivant du type, et ne lui envoie jamais le
document.

Un document n'est relu que lorsque son contenu change. Dans un PDF, chaque
passage garde sa page : un passage ne s'étend jamais sur deux pages, et
l'assistante voit la page de chaque résultat.

Les documents ont leurs propres limites : 32 Mo par document, vérifiés avant
toute lecture ou tout envoi, et 4 Mo de texte lu. Un document qui dépasse
une limite n'est pas indexé du tout, jamais en partie. Ces limites sont les
clés `max_document_mib` et `max_extracted_text_mib` de la section
`knowledge` du fichier de configuration.

### Livres EPUB

Les livres EPUB (`.epub`) sont indexés aussi, lus, soumis aux mêmes accords
et aux mêmes limites que les autres documents par **Réglages › Documents**, sous le type **Livres numériques** :
la [boîte à outils Kleia](toolkit.md) les convertit. Dans un livre, chaque
passage garde son chapitre : un passage ne s'étend jamais sur deux
chapitres, et l'assistante voit le titre du chapitre de chaque résultat. Un
livre protégé par des DRM n'est jamais envoyé : il est listé dans
**Non indexés**, comme protégé. Les livres MOBI et AZW ne sont pas lus.

Si vos listes de documents ont été enregistrées avant cette version, le
type **Livres numériques** n'a pas encore de module : ajoutez-en un, ou
cliquez sur **Utiliser la boîte à outils Kleia**.

### Non indexés

Un fichier qui ne peut pas être indexé n'arrête pas l'indexation : il est
listé sous **Indexation**, dans **Non indexés**, avec son nom et la raison :
protégé par un mot de passe ou par des DRM, illisible, au-delà d'une limite,
aucun texte trouvé (un PDF scanné), ou aucun module pour lire son type. Kleia ne
l'essaie plus tant qu'il ne change pas, ou que vous ne changez pas les
modules ou les accords dans **Réglages › Documents**, ou l'adresse de la
boîte à outils ; elle le réessaie
après un redémarrage. Les autres fichiers non indexés, d'un format que Kleia
ne lit pas, ne sont pas listés.

Pour arrêter d'indexer un fichier ou un dossier, cliquez sur sa corbeille.
Kleia cesse de le lire immédiatement, même en pleine indexation, et ce qu'il
contenait est retiré de l'index, sauf si un autre périmètre le contient
encore : l'assistante ne peut plus le trouver. Un fichier que vous supprimez
est retiré de l'index quand Kleia remarque le changement.

## Vos notes

Vos [notes](notes.md) peuvent aussi être cherchées par le sens. Dans un
périmètre, cliquez sur **Ajouter les notes** : chaque note est indexée, son
titre et son texte, et le périmètre affiche **Notes** avec le nombre de
notes et de passages que contient l'index. Les notes n'ont pas de règle :
un périmètre les contient toutes ou aucune.

L'index suit vos notes. Une note que vous créez ou modifiez dans Kleia, ou
que l'assistante écrit, est indexée de nouveau aussitôt ; une note que vous
supprimez quitte l'index immédiatement. Une note modifiée à la main dans
son fichier est vue en quelques minutes. Pour ne plus chercher dans vos
notes, cliquez sur la corbeille de **Notes**.

Si le moteur de recherche ou le stockage des vecteurs n'est pas sur cet
ordinateur, vos notes y sont envoyées pour être indexées : Kleia vous
demande d'abord de confirmer (« Vos notes partent vers … »).

## Vos conversations passées

L'assistante peut retrouver par le sens ce que vous vous êtes dit
auparavant. Dans un périmètre, cliquez sur **Ajouter les conversations** :
chaque conversation passée est indexée, échange par échange — ce que vous
avez écrit et ce que l'assistante a répondu, jamais un résultat d'outil,
une pièce jointe ou un résumé — et le périmètre affiche **Conversations**
avec le nombre de conversations et de passages que contient l'index.
Chaque passage indique la conversation dont il vient et sa date. Les
conversations n'ont pas de règle : un périmètre les contient toutes ou
aucune.

Une conversation est indexée une fois restée calme quelques minutes : une
conversation en cours n'est pas indexée de nouveau à chaque message. Une
conversation que vous supprimez quitte l'index immédiatement. Une recherche
ne renvoie jamais la conversation dans laquelle elle est lancée. Pour ne
plus chercher dans vos conversations, cliquez sur la corbeille de
**Conversations**.

**Les conversations incognito ne sont jamais indexées**, quels que soient
les interrupteurs de la [navigation privée](incognito.md). Une exception :
Kleia ne retient qu'une conversation était incognito que depuis cette
version. Une conversation incognito gardée dans votre historique
(interrupteur **Historique** désactivé) par une version précédente est
indexée comme les autres : supprimez-la avant d'ajouter vos conversations à
une portée. Un passage d'une
conversation qui contenait du contenu extérieur (une page web, un e-mail)
reste du contenu extérieur : la conversation qui le lit est marquée elle
aussi.

Si le moteur de recherche ou le stockage des vecteurs n'est pas sur cet
ordinateur, vos conversations y sont envoyées pour être indexées : Kleia
vous demande d'abord de confirmer (« Vos conversations partent vers … »).

## Votre mémoire

Ce dont l'assistante [se souvient](memory.md) peut aussi être cherché par le
sens, là où `memory.search` ne trouve que ses mots. Dans un périmètre,
cliquez sur **Ajouter la mémoire** : chaque souvenir est indexé, daté du
jour de son enregistrement, et le périmètre affiche **Mémoire** avec le
nombre de souvenirs et de passages que contient l'index. La mémoire n'a pas
de règle : un périmètre la contient toute ou pas du tout.

L'index suit la mémoire. Un souvenir que l'assistante enregistre est indexé
aussitôt ; un souvenir que vous supprimez dans **Réglages › Modules et
plugins › Mémoire** quitte l'index immédiatement. Pour ne plus chercher dans
votre mémoire, cliquez sur la corbeille de **Mémoire**.

Si le moteur de recherche ou le stockage des vecteurs n'est pas sur cet
ordinateur, vos souvenirs y sont envoyés pour être indexés : Kleia vous
demande d'abord de confirmer (« Vos souvenirs partent vers … »).

## Périmètres de recherche

Un périmètre est un ensemble nommé de sources, chacune avec ses **règles** :
ce qu'elle garde et ce qu'elle laisse de côté. Pour un dossier, une règle
écarte un dossier ou un fichier qu'il contient : cliquez sur **Exclure un
dossier de …** à côté du dossier, et choisissez ce qu'il faut écarter. La
section l'affiche sous le dossier (« Sauf … ») ; cliquez sur **Inclure de
nouveau …** pour le reprendre.

- **Default** est le périmètre où cherche l'assistante. Il est marqué
  **Par défaut** et ne peut pas être supprimé ; vous pouvez le renommer.
- Tapez un nom sous les périmètres et cliquez sur **Créer le périmètre**
  pour en ajouter un, pour un projet ou une partie de votre vie. Renommez
  un périmètre avec son crayon, supprimez-le avec sa corbeille.
- Une conversation cherche dans le périmètre choisi dans son panneau, ou,
  dans un [projet](projects.md#perimetre-de-recherche), dans celui du
  projet.
- Un fichier est indexé **une seule fois**, quel que soit le nombre de
  périmètres qui le contiennent : un périmètre limite seulement ce que
  trouve une recherche. Supprimer un périmètre retire de l'index ce
  qu'aucun autre périmètre ne contient.

Des fichiers, des dossiers, vos notes, vos conversations passées, votre
mémoire, des [e-mails](#indexer-des-e-mails) et des
[contacts](#indexer-des-contacts) peuvent être ajoutés aujourd’hui ; les
événements viendront avec leur propre module.

**L'assistante ne modifie jamais un périmètre.** Elle ne voit pas vos
périmètres, pas même leurs noms : Kleia lui transmet le périmètre par
défaut comme limite, et elle peut seulement resserrer une recherche à
l'intérieur (à un type de source, ou à une période), jamais chercher en
dehors.

## Indexer des e-mails

Un périmètre peut aussi contenir le courrier d'un compte e-mail : cliquez
sur **Ajouter des e-mails** dans le périmètre. Dans la fenêtre :

- **Compte** : choisissez l'un des comptes de
  [Réglages › Modules › E-mails](configuration.md#comptes-email). Les
  comptes IMAP, Gmail et Outlook peuvent être indexés ; ceux d'Apple Mail et
  d'Outlook classique sont grisés avec la raison.
- **Dossiers** : les dossiers du compte, lus sur son serveur. Cochez ceux à
  indexer ; aucun coché indexe tous les dossiers sauf la corbeille et le
  spam (les dossiers que le serveur désigne comme tels, et ceux qu'ils
  contiennent), pour qu'un e-mail que vous supprimez soit oublié ; cochez-les
  pour les indexer. Pour Gmail, les dossiers
  sont ses libellés (`INBOX`, `SENT`, `SPAM`, `TRASH` et les vôtres) : un
  message sous plusieurs libellés est indexé une seule fois avec tous, et
  chacun d'eux peut le garder ou l'écarter. Les libellés qui sont un état
  plutôt qu'un lieu (`UNREAD`, `STARRED`, `IMPORTANT`) ne sont pas
  proposés. Sans libellé coché, tous les messages sont indexés, sauf le
  spam et la corbeille. Pour Outlook, un sous-dossier est affiché avec son
  chemin (`Projets/Kleia`) et ne fait pas partie de son parent : cochez-le
  aussi pour l'indexer.
- **Expéditeurs à inclure** et **Expéditeurs à exclure** : des adresses
  (`ana@example.com`) ou des domaines entiers (`@newsletter.example.com`),
  séparés par des virgules. Avec des expéditeurs à inclure, seul leur
  courrier est gardé ; un expéditeur à exclure n'est jamais lu, même
  inclus. Une valeur qui n'est ni une adresse ni un `@domaine` est signalée
  en rouge et empêche l'enregistrement.
- **Depuis** : la date d'envoi du plus ancien e-mail gardé. Elle commence à
  il y a 12 mois ; **Les 3 derniers mois**, **Les 6 derniers mois** et
  **Les 12 derniers mois** écrivent la date correspondante, qui reste
  ensuite fixe. **Tout le courrier**, ou un champ vide, garde toutes les
  dates.
- **Contacts et groupes à inclure** et **Contacts et groupes à exclure**
  (quand les contacts d'un compte sont activés, voir
  [Contacts](#indexer-des-contacts)) : tapez au moins deux lettres d'un nom,
  d'une adresse ou d'un nom de groupe, et choisissez le contact ou le groupe dans la liste. Un contact
  vaut toutes ses adresses, un groupe les adresses de tous ses contacts,
  comme si vous les aviez tapées comme expéditeurs ; ils s'ajoutent aux
  expéditeurs ci-dessus. Kleia les relit à chaque passe d'indexation : un
  contact qui gagne une adresse élargit la règle à la passe suivante. Un
  contact ou un groupe qui n'existe plus, ou dont les contacts ont été
  désactivés, ne garde aucun courrier quand il est inclus et n'exclut rien
  quand il est exclu ; la source le signale (« Un contact ou un groupe
  nommé par une règle de « work » n’existe plus, ou ses contacts sont
  désactivés : cette règle ne garde aucun e-mail. »), et la fenêtre
  l'affiche comme **Contact ou groupe introuvable** : retirez-le, ou
  choisissez-en un autre. Pendant que la fenêtre lit les noms, une règle
  affiche **Lecture du contact…** ; quand son compte est illisible pour
  l'instant (hors ligne, une connexion à renouveler), elle affiche
  **Contact ou groupe (son compte est illisible pour l’instant)** : la
  règle existe toujours, gardez-la.

Cliquez sur **Enregistrer** : l'indexation démarre aussitôt. La source
affiche le compte, ses dossiers et sa date ; son crayon rouvre la même
fenêtre pour changer les règles, sa corbeille la retire. Un compte est indexé une seule fois, quel
que soit le nombre de sources qui l'utilisent, et chaque source de ce
compte affiche sa progression (« 1 240 / 8 300 e-mails », ou « 1 240
e-mails » tant que le total n'est pas connu). Quand le compte échoue, la
source dit pourquoi (« Le serveur de messagerie de « work » a refusé les
identifiants. ») avec **Reconnecter**, qui ouvre le compte dans
**Réglages › Modules › E-mails** : ce qui en était déjà indexé reste
trouvable jusqu'à la prochaine passe qui atteint le serveur.

Kleia ne fait que lire : il ne marque jamais un e-mail comme lu, n'en
déplace ni n'en supprime aucun. L'index suit la boîte aux lettres à chaque
passe : un e-mail que vous supprimez (déplacé dans la corbeille, sauf si
la source coche la corbeille), ou que vous sortez des dossiers,
expéditeurs ou dates de la source, est oublié à la passe suivante, comme le
courrier d'une source que vous retirez, sauf si une autre source le garde,
et celui d'un compte que vous retirez des réglages.

**Ce qui quitte cet ordinateur.** Le contenu de chaque e-mail indexé, son
objet, son expéditeur et son texte, est envoyé au moteur de recherche et
conservé dans le stockage des vecteurs, comme le contenu de vos fichiers.
Quand le moteur est un fournisseur sur un autre ordinateur, ou que le
stockage est un serveur Qdrant ou la boîte à outils Kleia sur un autre
ordinateur non marqué de confiance, enregistrer une source e-mail vous le demande d'abord et nomme
où part le courrier (« Le contenu de vos e-mails indexés est envoyé à
openai. ») ; **Annuler** n'enregistre rien. Un module de documents sur un
autre ordinateur que vous avez déjà autorisé à lire vos documents (voir
[Documents](documents.md#les-documents-qui-quittent-cet-ordinateur)) est nommé aussi, puisqu'il lit
les pièces jointes (« Les pièces jointes de vos e-mails indexés sont
envoyées à …, qui lit vos documents. »). La question revient pour chaque
source e-mail que vous ajoutez. Avec un moteur, un stockage et des modules
de documents sur cet ordinateur, ou de confiance, rien n'est demandé. Changer de moteur ou de
stockage le signale aussi pour vos e-mails.

### Pièces jointes

Les pièces jointes d'un e-mail indexé sont indexées aussi : une recherche
trouve les mots d'un PDF joint à un e-mail, et le résultat nomme cet
e-mail, son compte, ses dossiers, son expéditeur et sa date, comme si le
texte était celui de l'e-mail. Une pièce jointe est lue comme un document
d'un dossier indexé (voir [Documents PDF et Office](#documents-pdf-et-office)) :
par les modules de **Réglages › Documents**, et par un module sur un autre
ordinateur seulement si vous y avez consenti ; le consentement dit que les
pièces jointes de vos e-mails indexés sont envoyées aussi. Les pièces
jointes en texte brut (`.txt`, `.md`, `.csv`…) sont lues telles quelles.
Une image affichée dans un e-mail n'est pas une pièce jointe. Les pièces
jointes d'un e-mail qu'une règle écarte ne sont jamais lues, et elles sont
oubliées avec leur e-mail.

Deux limites bornent ce qui est récupéré, sans réglage à l'écran : une
pièce jointe de plus de 10 Mo, jugée sur la taille que le serveur annonce
avant tout téléchargement, et une pièce jointe d'un format écarté ne sont
jamais téléchargées. Pour les changer, modifiez `config.yaml` :

```yaml
knowledge:
  email_attachments:
    max_mib: 20
    types: [pdf, docx, txt]
```

`types` contient des extensions sans leur point ; par défaut, tous les
formats que l'index des fichiers lit. Une pièce jointe trop grande, d'un
format écarté, qu'aucun module ne lit, ou dont le texte ne peut être lu
(protégée par un mot de passe, un scan sans texte) est ignorée et comptée :
la source l'affiche à côté de sa progression (« 1 240 / 8 300 e-mails ·
3 pièces jointes ignorées »), et celle qui n'a pu être lue figure aussi
dans [Non indexés](#non-indexes). Une pièce jointe ignorée est retentée
quand vous changez les modules, les consentements ou ces limites, ou après
un redémarrage.

## Indexer des contacts

Un périmètre peut aussi contenir les contacts d'un compte de contacts (un
compte Gmail ou Outlook dont les contacts sont activés dans **Réglages ›
Contacts**, les contacts d'une app de cet ordinateur, un serveur CardDAV ou
un fichier ou dossier `.vcf`, voir [CardDAV et .vcf](carddav-vcf.md)) : cliquez sur
**Ajouter des contacts** dans le périmètre. Dans la fenêtre, choisissez le
**Compte**, puis, si vous le souhaitez, des **Groupes à inclure** (aucun
coché : tous les contacts) et des **Groupes à laisser de côté**. Cliquez
sur **Enregistrer** : l'indexation démarre aussitôt.

Chaque contact est indexé comme un passage : ses noms, son organisation,
son poste, ses e-mails, ses téléphones, ses adresses postales et ses notes
(ni son anniversaire ni ses pages web). La source affiche le compte et les
groupes qu'elle garde, et la progression de son compte (« 120 / 340
contacts ») ; son crayon change les groupes, sa corbeille la retire. À
chaque passe, Kleia relit les contacts du compte : un nouveau contact est
indexé, un contact modifié est indexé à nouveau, et celui que vous
supprimez, ou sortez des groupes, est oublié. Quand le compte est
injoignable, ce qui en était indexé reste trouvable jusqu'à la passe
suivante qui l'atteint.

Un passage de contact trouvé par une recherche est un contenu tiers : il
contamine la conversation au titre de la source **Contacts** de
[Réglages › Contamination](external-content.md), même si vous avez choisi
que la recherche sémantique elle-même ne le fasse plus. Ce qui quitte cet
ordinateur est demandé comme pour les e-mails : avec un moteur de
recherche ou un stockage sur un autre ordinateur, enregistrer une source
de contacts nomme où vont les contacts (« Le contenu de vos contacts
indexés est envoyé à openai. »).

## Suivre l'indexation

Le bloc **Indexation** indique combien de fichiers sont à jour, le fichier
en cours de lecture et les fichiers qui n'ont pas pu être indexés (voir
« Non indexés » plus haut). Si l'indexation s'arrête, la raison est affichée
(un fournisseur qui refuse sa clé, un moteur de recherche ou un module de
documents qui ne répond pas…) ;
elle repart d'elle-même quelques minutes plus tard, ou dès que vous modifiez
les réglages.

## Le moteur de recherche

Kleia n'a pas de moteur de recherche à lui : il ne télécharge ni n'exécute
aucun modèle. Tant que vous n'avez pas choisi de moteur, **Aucun moteur** est
sélectionné et la recherche sémantique est désactivée : rien n'est indexé, et
la recherche de l'assistante lui indique qu'aucun moteur n'est choisi. Si
l'indexation s'arrête sur « Aucun moteur d’embeddings n’est choisi »,
choisissez-en un ici.

Choisissez **Avec un fournisseur** : un fournisseur OpenAI,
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

Pour tout garder sur cet ordinateur, lancez la
[boîte à outils Kleia](toolkit.md), ou LM Studio ou Ollama, et choisissez-la
ici.

Changer de moteur réindexe tout, car les résultats de deux moteurs ne se
comparent pas. Un index construit par le moteur qu'embarquaient les versions
précédentes de Kleia est réindexé de la même façon dès que vous choisissez un
moteur. Kleia vous demande d'abord de confirmer ; les recherches
trouvent moins de choses tant que ce n'est pas terminé.

## Le stockage des vecteurs

Le stockage des vecteurs est l'endroit où vit l'index. Par défaut, il est
**Sur cet ordinateur**, dans le dossier de Kleia. Vous pouvez choisir
**Qdrant** à la place : un serveur Qdrant (version 1.10 ou plus récente) que
vous hébergez ou louez. Indiquez son **Adresse** (`http://` ou `https://`) :
son adresse gRPC, port 6334 si aucun n'est donné, pas le port REST 6333
(détails dans [Configuration](configuration.md#recherche-semantique)) ;
sa **Clé d'API** s'il en a une, et une **Collection** (vide : `kleia`).
Utilisez une collection par ordinateur : chaque passe retire de la
collection les fichiers et e-mails qui ne sont pas des sources de cet
ordinateur, et
deux ordinateurs qui écrivent dans la même collection défont le travail
l'un de l'autre. La clé est conservée dans le trousseau du système, jamais
dans le fichier de configuration, et n'est envoyée qu'à l'adresse pour
laquelle elle a été saisie : après avoir changé l'adresse du serveur,
saisissez de nouveau la clé. Laissez le champ vide pour garder la clé
enregistrée.

Cliquez sur **Tester la connexion** pour vérifier le serveur avant de le
choisir : Kleia lit sa version, vérifie la clé, et vérifie que la
collection, si elle existe déjà, est celle de Kleia (« Connecté au
serveur. »). Le test ne crée ni ne supprime jamais rien ; Kleia ne supprime
jamais une collection qui n'est pas la sienne, choisissez donc un autre nom
si la section indique que la collection appartient à un autre outil. Tester
n'enregistre rien.

Un serveur sur un autre ordinateur reçoit le contenu de chaque fichier
indexé : la confirmation le dit (« Le contenu de vos fichiers indexés est
envoyé à qdrant.example.com. »), et confirmer vaut accord, gardé avec sa
date tant que vous gardez le même serveur et la même collection. Un serveur
sur cet ordinateur (`localhost`, `127.0.0.1`, `::1`) ne demande aucun
accord, pas plus qu'un serveur que vous marquez **Serveur de confiance**,
un serveur de votre propre réseau par exemple. Seuls les fichiers et e-mails
que vous avez choisis sont indexés : rien de ce qui est écrit en mode
incognito n'atteint le stockage.

Vous pouvez aussi choisir **Boîte à outils Kleia** : l'index vit avec la
[boîte à outils Kleia](toolkit.md#index-semantique), quand sa passerelle en
héberge un. Il n'y a ni adresse, ni clé, ni collection à donner : la
section montre l'adresse de la boîte à outils (« Utilise la boîte à outils
Kleia à … »), qui se change dans **Réglages › Boîte à outils Kleia**. La
boîte à outils garde un index par ordinateur : Kleia ne cherche que dans
l'index de cet ordinateur (son identifiant n'est pas un secret, voir
[la boîte à outils Kleia](toolkit.md#index-semantique)). **Tester la connexion** demande à la
boîte à outils de vérifier son index, en lecture seule ; une boîte à outils
qui n'en héberge pas le dit (« Cette boîte à outils Kleia n'héberge pas
d'index sémantique. »). Une boîte à outils sur un autre ordinateur, non
marquée de confiance, reçoit le contenu de chaque fichier indexé : la
confirmation le dit, et confirmer vaut accord. Une nouvelle adresse de la
boîte à outils le retire, comme pour ses autres capacités.

Changer de stockage réindexe tout dans le nouveau, qui démarre vide ;
l'ancien est laissé tel quel, et y revenir n'indexe que ce qui a changé
depuis. Si le serveur ne répond plus ou refuse la clé, la raison s'affiche
avec le stockage et la recherche échoue : Kleia ne cherche jamais dans
l'index de cet ordinateur à la place.

## Comment l'assistante l'utilise

L'assistante appelle l'outil `knowledge.search` quand vos fichiers peuvent
l'aider. Il s'exécute de lui-même, sans vous demander, car il ne lit que ce
que vous avez choisi d'indexer, et seulement dans le périmètre par défaut.
Chaque résultat est un passage avec la source dont il provient, et sa page
dans un PDF ou son chapitre dans un livre ; développez le bloc d'outil pour les lire.

Les passages sont du contenu de fichiers, que n'importe qui peut avoir écrit :
une fois que l'assistante les a lus, la conversation est marquée comme
contenant du contenu externe, et chaque action qui a un effet vous demande
d'abord votre accord. Voir [Contenu externe](external-content.md).

Vous pouvez désactiver l'outil dans **Réglages › Modules et plugins ›
Recherche sémantique**, ou changer sa règle dans **Permissions**.
