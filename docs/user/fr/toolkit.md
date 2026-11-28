# Boîte à outils auto-hébergée

La boîte à outils Kleia est un ensemble de services que vous faites tourner
sur votre propre ordinateur avec Docker. Elle donne à Kleia trois capacités
sans rien envoyer à un service en ligne :

- la **transcription** des enregistrements et des réunions (faster-whisper,
  modèle `Systran/faster-whisper-small`) ;
- l'**analyse de documents** : PDF, scans, images et documents Office
  transformés en texte, avec OCR (docling), et livres EPUB découpés en
  chapitres (pandoc) ;
- les **embeddings** de la recherche sémantique (le modèle multilingue
  granite, celui que Kleia utilise sur cet ordinateur), et, avec le profil
  `qdrant`, l'**index sémantique** lui-même.

Les trois sont joignables à une seule adresse, `http://127.0.0.1:8765`, où
la passerelle de la boîte à outils répond à Kleia en gRPC.

Un document ou un enregistrement est envoyé à la boîte à outils en petits
morceaux, puis lu ou transcrit à son tour, un à la fois : un long document
peut prendre plusieurs minutes (Kleia attend jusqu'à 30 minutes), un long
enregistrement davantage (Kleia attend jusqu'au double de la durée
maximale qu'il accepte, deux heures avec les 60 minutes par défaut).
Derrière la passerelle, une petite base de données (Redis) suit le travail
en cours, et un volume disque garde les fichiers jusqu'à ce qu'ils soient
lus.

## Avant de commencer

- [Docker](https://docs.docker.com/get-docker/) avec Docker Compose
  (Docker Desktop sur macOS et Windows).
- Une copie du dépôt Kleia, pour son fichier `compose.yaml` et son dossier
  `toolkit/`.
- Environ **12 Go d'espace disque libre** : environ 11 Go d'images et
  850 Mo de modèles, téléchargés une fois, plus la place des documents en
  attente de lecture (2 Go au plus par défaut,
  `KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`).
- Environ **4 Go de mémoire** pour la boîte à outils une fois qu'elle a
  servi ; les gros documents en demandent davantage. Donnez au moins 8 Go à
  Docker.

## La démarrer

Depuis le dossier du dépôt :

```sh
task toolkit:up
```

ou, sans Task :

```sh
docker compose up -d
```

Le premier démarrage construit la passerelle, télécharge les images et les
modèles et peut prendre un moment. `task toolkit:up` écrit aussi, une fois,
un mot de passe aléatoire pour la base de données de la boîte à outils dans
le fichier `.env` du dossier du dépôt ; avec `docker compose` seul,
définissez vous-même `KLEIA_TOOLKIT_REDIS_PASSWORD`. Pour vérifier que la boîte à outils
répond, ouvrez la section **Boîte à outils Kleia** des réglages : elle
indique « La boîte à outils répond. » une fois la passerelle démarrée (voir
[Configuration](configuration.md#boite-a-outils-kleia)). Pour arrêter la boîte à outils, lancez `task toolkit:down`
(ou `docker compose down`) : les modèles restent téléchargés pour le
prochain démarrage.

## Services optionnels

Trois autres services peuvent être démarrés avec la boîte à outils, chacun
sur cet ordinateur seulement :

| Profil | Service | Adresse |
| --- | --- | --- |
| `qdrant` | [Qdrant](https://qdrant.tech), un moteur de recherche pour la [recherche sémantique](semantic-search.md) | `http://127.0.0.1:6334` (gRPC) |
| `ollama` | [Ollama](https://ollama.com), des modèles de langage locaux | `http://127.0.0.1:11434` |
| `searxng` | [SearXNG](https://docs.searxng.org), pour la [recherche web](web-search.md), sortie JSON activée | `http://127.0.0.1:8888` |

Nommez ceux que vous voulez :

```sh
PROFILES="qdrant searxng" task toolkit:up
docker compose --profile qdrant --profile searxng up -d
```

Avec `qdrant`, la passerelle de la boîte à outils y héberge l'index
sémantique : choisissez **Boîte à outils Kleia** comme stockage des vecteurs
dans **Réglages › Recherche sémantique** (voir [plus bas](#index-semantique)).
Son adresse permet aussi à Kleia de l'utiliser directement, comme stockage
**Qdrant**. Donnez Ollama à Kleia comme fournisseur, et SearXNG dans les
réglages de la recherche web.

## Index sémantique

Démarrée avec le profil `qdrant`, la passerelle héberge l'index sémantique
de Kleia (`task toolkit:up` règle `KLEIA_TOOLKIT_QDRANT_URL` pour cela). Sur
un serveur, réglez `KLEIA_TOOLKIT_QDRANT_URL` sur l'adresse gRPC de Qdrant,
et `KLEIA_TOOLKIT_QDRANT_API_KEY` s'il a une clé ; les noms des collections
commencent par `KLEIA_TOOLKIT_QDRANT_COLLECTION` (`kleia` par défaut). Sans
lui, Kleia indique « Cette boîte à outils Kleia n'héberge pas d'index
sémantique ».

La boîte à outils garde **un index par ordinateur** : chaque installation
de Kleia a son propre identifiant, et Kleia ne cherche que dans l'index de
cet ordinateur. L'identifiant sépare les ordinateurs, ce n'est pas un
secret : quiconque détient la clé de la boîte à outils pourrait nommer
l'identifiant d'un autre ordinateur, ne la confiez donc qu'à des personnes
avec qui vous partageriez le contenu indexé. Un ordinateur réinstallé, ou dont le dossier de
données de Kleia a été supprimé, démarre un nouvel index : l'ancien reste
sur le serveur, dans sa collection `kleia-<identifiant>`, jusqu'à ce que
vous l'y supprimiez.

## L'utiliser dans Kleia

Ouvrez **Réglages › Boîte à outils Kleia** et gardez l'adresse
`http://127.0.0.1:8765`, celle par défaut (voir
[Configuration](configuration.md#boite-a-outils-kleia)). Choisissez ensuite la boîte à
outils Kleia pour les capacités voulues : transcription, analyse de
documents, recherche sémantique (les embeddings, et le stockage des
vecteurs).

Si la boîte à outils ne tourne pas, Kleia le dit et n'envoie votre contenu
nulle part ailleurs. Si elle est occupée (trop de documents en attente, ou
plus de place pour un nouveau), Kleia indique « La boîte à outils Kleia est
occupée : réessayez dans quelques minutes. » et ne réessaie pas tout seul
(la recherche sémantique liste le document comme non indexé et le reprend
à son passage suivant) ;
un document que la boîte à outils a mis plus de 30 minutes à lire a son
propre message, tout comme un enregistrement qu'elle a mis plus du double
de la durée maximale à transcrire.

Un enregistrement part entier vers la boîte à outils, jamais découpé. Avec
ffmpeg installé, Kleia n'envoie que le son d'une vidéo, compressé sans
perte (FLAC), si bien que son image ne quitte jamais votre ordinateur ; un
enregistrement que la boîte à outils accepte tel quel (MP3, M4A, WAV…)
part tel quel. La boîte à outils refuse un enregistrement au-delà de sa
propre limite de taille, 256 Mio par défaut
(`KLEIA_TOOLKIT_AUDIO_MAX_BYTES` côté boîte à outils), et celui qui dure
plus que la durée maximale de vos réglages, même si aucun ffmpeg ne l'a
mesuré sur votre ordinateur.

Si vous relevez la durée maximale des enregistrements
(`max_audio_minutes`, voir [Configuration](configuration.md)) au-delà de
60 minutes, relevez aussi celle de la boîte à outils :
`KLEIA_TOOLKIT_SPEACHES_TIMEOUT` (115 minutes par défaut) doit rester
sous le double de votre durée maximale, sinon la boîte à outils abandonne
un long enregistrement avant Kleia.

Une boîte à outils lancée avec `KLEIA_TOOLKIT_API_KEY` demande cette clé :
saisissez-la dans le champ **Clé d’API** de la même section et enregistrez
(voir [Configuration](configuration.md#boite-a-outils-kleia)). Kleia la
garde dans le trousseau du système et ne l'envoie qu'à cette adresse, par
`https://`, ou par `http://` vers cet ordinateur seulement. La boîte à
outils sur cet ordinateur n'en demande pas.

## Mettre à jour la boîte à outils

Une nouvelle version de Kleia peut demander une boîte à outils plus
récente. Kleia dit alors « Votre boîte à outils Kleia n’est plus à jour :
mettez-la à jour sur votre serveur. » là où une capacité a échoué, n'envoie
rien à l'ancienne boîte à outils, et la section **Boîte à outils Kleia**
des réglages montre la version de la boîte à outils et la révision d'API
que demande cette version de Kleia.

Pour mettre à jour la boîte à outils, depuis le dossier du dépôt, sur
l'ordinateur qui la fait tourner :

```sh
git pull
task toolkit:up
```

ou, sans Task :

```sh
git pull
docker compose pull && docker compose up -d --build
```

Les modèles restent téléchargés. Ouvrez ensuite **Réglages › Boîte à outils
Kleia** : elle indique « La boîte à outils répond. » une fois la nouvelle
passerelle lancée, et Kleia s'en sert dès l'appel suivant, sans
redémarrer.

## Confidentialité

La boîte à outils que vous lancez avec `task toolkit:up` reste sur cet
ordinateur : son adresse est liée à la boucle locale (`127.0.0.1`), aucune
autre machine de votre réseau ne peut la joindre, et Kleia ne demande aucun
consentement pour l'utiliser. Vos enregistrements, documents et notes ne
quittent jamais l'ordinateur. Une boîte à outils que vous faites tourner sur
un autre ordinateur se joint avec une clé d’API, et Kleia demande votre
accord avant de lui envoyer votre contenu.

Ce que la boîte à outils garde, et combien de temps :

- un document ou un enregistrement est gardé sur le disque de la boîte à
  outils jusqu'à ce qu'il soit lu ou transcrit, puis supprimé ; celui que
  Kleia abandonne avant sa lecture (boîte à outils occupée, lecture
  annulée) est supprimé aussitôt, et celui dont l'envoi n'a jamais été
  terminé au bout d'une heure au plus ;
- le texte qui en est lu, ou sa transcription, est gardé dans la base de
  données de la boîte à outils jusqu'à ce que Kleia le récupère, 15 minutes
  au plus ; le fichier journal de la base (append-only) sur le disque de la
  boîte à outils peut le garder un peu plus longtemps, jusqu'à ce que la
  base compacte ce fichier ; la transcription d'un enregistrement trop long
  est abandonnée, jamais gardée ;
- les journaux de la boîte à outils ne nomment aucun document ni
  enregistrement et n'en contiennent aucun texte.

Les images et les modèles sont téléchargés depuis Docker Hub, GitHub, Quay
et Hugging Face la première fois ; ensuite, les services fonctionnent hors
ligne. SearXNG, si vous le démarrez, envoie vos recherches web aux moteurs
de recherche, comme toute recherche web.
