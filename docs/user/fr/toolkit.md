# Boîte à outils auto-hébergée

La boîte à outils Kleia est un ensemble de services que vous faites tourner
vous-même avec Docker, sur votre propre ordinateur ou sur un serveur à
vous. Elle donne à Kleia ces capacités sans rien envoyer à un service en
ligne :

- la **transcription** des enregistrements et des réunions (faster-whisper,
  modèle `deepdml/faster-whisper-large-v3-turbo-ct2` par défaut, voir
  [plus bas](#modele-de-transcription)) ;
- l'**analyse de documents** : PDF, scans, images et documents Office
  transformés en texte, avec OCR (docling), et livres EPUB découpés en
  chapitres (pandoc). La boîte à outils est le seul lecteur de documents de
  Kleia : sans elle, Kleia ne lit un PDF ou une image qu'à travers un modèle
  qui l'accepte en pièce jointe (voir [Documents](documents.md)) ;
- les **embeddings** de la recherche sémantique (le modèle multilingue
  granite, celui que Kleia utilise sur cet ordinateur), et, avec Qdrant,
  l'**index sémantique** lui-même ;
- un **modèle léger** (Qwen3 4B) pour les petits plus : la suggestion de
  votre prochain message, les titres de vos conversations et le résumé
  d'une commande à confirmer (voir [Modèle léger](light-model.md) et
  [plus bas](#modele-leger)).

Toutes sont joignables à une seule adresse, où la passerelle de la boîte à
outils répond à Kleia en gRPC : `http://127.0.0.1:8765` sur cet ordinateur,
ou `https://` et votre domaine sur un serveur.

Un document ou un enregistrement est envoyé à la boîte à outils en petits
morceaux, puis lu à son tour : un long peut prendre plusieurs minutes
(Kleia attend jusqu'à 30 minutes pour un document, deux fois
`max_audio_minutes` pour un enregistrement). Derrière la passerelle, une
petite base de données (Redis) suit le travail en cours, et un volume
disque garde ce qui a été envoyé jusqu'à sa lecture.

## Avant de commencer

Sur cet ordinateur ou sur un serveur :

- [Docker](https://docs.docker.com/get-docker/) avec Docker Compose
  (Docker Desktop sur macOS et Windows).
- Une copie du dépôt Kleia, pour son fichier `compose.yaml` et son dossier
  `toolkit/` (sur un serveur, Dokploy le récupère depuis Git).
- Environ **13 Go d'espace disque libre** : environ 11 Go d'images et
  2,3 Go de modèles, téléchargés une fois, plus la place de ce qui attend
  sa lecture (2 Go au plus par défaut, `KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`).
- Environ **4 Go de mémoire** pour la boîte à outils une fois qu'elle a
  servi ; les gros documents en demandent davantage. Donnez au moins 8 Go à
  Docker.

Sur un serveur, en plus :

- avec Dokploy : [Dokploy](https://dokploy.com) installé, avec son
  Traefik qui répond sur les ports 80 et 443 ; sur une VM à vous : Ubuntu
  22.04 ou 24.04, avec les ports 80 et 443 ouverts sur Internet ;
- un nom de domaine dont vous pouvez modifier le DNS ;
- un serveur de **4 vCPU et 8 Go de mémoire**, sans GPU. Sans GPU, tout
  tourne sur le processeur : une page de PDF prend quelques secondes, et un
  enregistrement d'une heure prend des minutes à transcrire, des dizaines
  de minutes sur un petit serveur. Avec un GPU NVIDIA, ajoutez
  `compose.gpu.yaml` (voir plus bas) : documents et enregistrements vont
  alors bien plus vite.

## Sur cet ordinateur

Depuis le dossier du dépôt :

```sh
task toolkit:up
```

Le premier démarrage construit la passerelle, télécharge les images et les
modèles et peut prendre un moment. `task toolkit:up` écrit aussi, une fois,
un mot de passe aléatoire pour la base de données de la boîte à outils dans
le fichier `.env` du dossier du dépôt, et le garde aux démarrages
suivants. La boîte à outils sur cet ordinateur ne demande aucune clé
d'API : son adresse est liée à la boucle locale (`127.0.0.1`), aucune autre
machine ne peut la joindre.

Pour héberger aussi l'index sémantique, démarrez-la une fois avec le
profil `qdrant` :

```sh
PROFILES=qdrant task toolkit:up
```

`task toolkit:up` enregistre ce choix dans `.env`
(`COMPOSE_PROFILES=qdrant` et `KLEIA_TOOLKIT_QDRANT_URL=http://qdrant:6334`) :
les démarrages suivants gardent l'index sémantique, avec ou sans Task.
Pour le désactiver, arrêtez la boîte à outils et redémarrez-la avec
`PROFILES=none`, qui retire ces deux lignes de `.env` :

```sh
task toolkit:down
PROFILES=none task toolkit:up
```

Sans Task, écrivez vous-même les variables dans le fichier `.env` du
dossier du dépôt : `KLEIA_TOOLKIT_REDIS_PASSWORD` (une longue valeur
aléatoire, par exemple tirée de `openssl rand -hex 32`), et pour l'index
sémantique les deux lignes ci-dessus. Docker Compose lit `.env` à chaque
démarrage :

```sh
docker compose up -d --build
```

Pour vérifier que la boîte à outils répond, ouvrez la section **Boîte à
outils Kleia** des réglages : elle indique « La boîte à outils répond. »
une fois la passerelle démarrée (voir
[Configuration](configuration.md#boite-a-outils-kleia)). Pour arrêter la
boîte à outils, lancez `task toolkit:down` (ou `docker compose down`) : les
modèles restent téléchargés pour le prochain démarrage.

Le Qdrant de la boîte à outils n'a pas d'adresse à lui : Kleia ne le joint
que par la passerelle, comme stockage **Boîte à outils Kleia** (voir
[L'index sémantique](#index-semantique)). La boîte à outils ne fournit pas
de moteur de recherche web.

## Sur un serveur (Dokploy)

Sur un serveur, la boîte à outils tourne derrière le Traefik de Dokploy,
qui la sert en `https://` sur votre domaine, et demande une clé d'API.
L'index sémantique y est toujours actif. Ses deux fichiers compose sont
`compose.yaml`, le même que sur cet ordinateur, et `compose.dokploy.yaml`,
qui ajoute seulement le domaine, la clé et le réseau du proxy, et lance
l'image publiée de la passerelle au lieu de la construire.

1. Dans Dokploy, créez un service **Compose** depuis Git : le dépôt Kleia,
   sa branche, et le chemin compose `./compose.yaml`. Faites ensuite
   déployer les deux fichiers ensemble : dans l'onglet **Advanced** du
   service, réglez la commande sur

   ```sh
   compose -p <le nom d'application du service> -f ./compose.yaml -f ./compose.dokploy.yaml up -d --pull always --remove-orphans
   ```

   Sur un serveur avec un GPU NVIDIA, ajoutez `-f ./compose.gpu.yaml` après
   `compose.dokploy.yaml` : la conversion des documents, la transcription
   et les embeddings tournent alors sur le GPU. Le serveur a besoin du
   pilote NVIDIA et du
   [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html)
   configuré pour Docker ; `docker run --rm --gpus all ubuntu nvidia-smi`
   doit afficher le GPU.

2. Dans l'onglet **Environment**, définissez quatre variables :

   ```sh
   KLEIA_TOOLKIT_GATEWAY_IMAGE=easycraft/kleia-toolkit-gateway:latest
   KLEIA_TOOLKIT_DOMAIN=toolkit.example.com
   KLEIA_TOOLKIT_API_KEY=<la sortie de : openssl rand -hex 32>
   KLEIA_TOOLKIT_REDIS_PASSWORD=<la sortie de : openssl rand -hex 32>
   ```

   La clé doit faire au moins 32 caractères : la passerelle refuse de
   démarrer avec une clé plus courte. Aucune des quatre n'a de valeur par
   défaut : un déploiement sans elles s'arrête et nomme celle qui manque.
   L'image est celle que le projet Kleia publie sur Docker Hub une fois ses
   tests passés sur `main` ; `:latest` la suit, une étiquette `:sha-…`
   fige une version.
3. N'ajoutez **aucun domaine** dans l'onglet **Domains** de Dokploy :
   `compose.dokploy.yaml` indique déjà à Traefik où est la boîte à outils,
   et la sert en HTTP/2, dont gRPC a besoin.
4. Chez votre fournisseur DNS, ajoutez un **enregistrement A** du domaine
   vers l'adresse IP du serveur, puis **Deploy**. Le premier déploiement
   télécharge l'image de la passerelle, les autres images et les modèles ;
   Traefik obtient le certificat du domaine auprès de Let's Encrypt.
5. Dans Kleia, ouvrez **Réglages › Boîte à outils Kleia** : saisissez
   l'adresse `https://toolkit.example.com` et la clé dans **Clé d’API**,
   puis **Enregistrer** (voir
   [Configuration](configuration.md#boite-a-outils-kleia)). La section
   indique « La boîte à outils répond. » une fois que tout fonctionne.
6. Après chaque mise à jour de Kleia, redéployez aussi la boîte à outils
   (voir [plus bas](#mettre-a-jour-la-boite-a-outils)) : une nouvelle
   version de Kleia peut demander une passerelle plus récente.

La clé protège tout sauf le contrôle de santé de la passerelle et sa
version, que quiconque joint le domaine peut lire. Ne confiez la clé qu'à
des personnes avec qui vous partageriez votre contenu.

## Sur une VM à vous

Sans Dokploy, un script installe la boîte à outils sur n'importe quelle VM
Ubuntu 22.04 ou 24.04, chez n'importe quel hébergeur, avec ou sans GPU
NVIDIA. Il installe Docker et, si la VM utilise son GPU NVIDIA, le pilote
NVIDIA et le NVIDIA Container Toolkit ; il lance ensuite `compose.yaml`
avec `compose.vm.yaml` (et `compose.gpu.yaml` sur un GPU) dans
`/opt/kleia-toolkit`. Un serveur Caddy dans la pile obtient le certificat
du domaine auprès de Let's Encrypt et sert la boîte à outils en
`https://`. L'index sémantique y est toujours actif, et une clé d'API est
exigée.

1. Chez votre fournisseur DNS, ajoutez un **enregistrement A** du domaine
   vers l'adresse IP de la VM, et ouvrez les ports 80 et 443 dans le
   pare-feu de l'hébergeur. Let's Encrypt a besoin des deux avant le
   premier démarrage : il joint la VM sur les ports 80 et 443 eux-mêmes.
   Si l'hébergeur place la VM derrière un NAT et lui attribue d'autres
   ports publics (comme `:20001`), voir [Derrière un NAT](#derriere-un-nat).
2. Sur la VM, récupérez le dépôt et lancez le script en root :

   ```sh
   sudo apt-get update
   sudo apt-get install -y git
   git clone https://github.com/EasyCraft888/kleia.git
   cd kleia
   sudo deploy/toolkit/setup.sh
   ```

   Tant que le dépôt est privé, `git clone` demande un nom d'utilisateur
   GitHub et, à la place du mot de passe, un jeton d'accès personnel qui
   peut lire le dépôt.

   Répondez ensuite aux questions du script. Il ne demande que les
   réglages qu'il ne connaît pas encore, chacun avec une valeur par
   défaut entre crochets (Entrée la garde) :

   - **Toolkit domain** : le domaine de l'enregistrement A de l'étape 1.
     Il n'a pas de valeur par défaut.
   - **Public port** : gardez 443, sauf si l'hébergeur attribue un autre
     port public au port 443 de la VM (voir
     [Derrière un NAT](#derriere-un-nat)).
   - **Gateway image** : le serveur de la boîte à outils, tel que le
     publie le projet Kleia sur Docker Hub (voir
     [Sur un serveur](#sur-un-serveur-dokploy)). Gardez la valeur par
     défaut, sauf si vous publiez votre propre image.
   - **Docling replicas** : combien de documents la boîte à outils
     convertit à la fois. La conversion est l'étape la plus lente sous la
     charge : avec plus de conteneurs, la boîte à outils envoie chaque
     document au moins occupé. Sur un GPU, chaque conteneur charge ses
     propres modèles dans la mémoire du GPU : vérifiez avec `nvidia-smi`
     qu'il reste de la place avant d'en ajouter un.
   - **Transcription model** : le modèle faster-whisper qui transcrit
     l'audio (voir [Modèle de transcription](#modele-de-transcription)).
   - **Use the NVIDIA GPU?** : posée seulement si la VM a un GPU NVIDIA.
     Oui installe le pilote et le Container Toolkit, et fait tourner la
     conversion, la transcription et les embeddings sur le GPU ; non les
     garde sur le processeur.
   - **Let the script manage the firewall?** : oui active ufw avec
     seulement SSH, 80 et 443 ouverts. Répondez non si vous gérez
     vous-même le pare-feu de la VM.
   - **Forward the toolkit's logs elsewhere with Vector?** : non garde les
     logs sur la VM. Oui demande la destination et ses informations (voir
     [Envoyer les logs](#envoyer-les-logs)).

   Il enregistre chaque réponse dans `/opt/kleia-toolkit/.env` et ne la
   redemande plus.

   Si le pilote NVIDIA demande un redémarrage, le script redémarre la VM
   et termine tout seul (`journalctl -u kleia-toolkit-setup` le suit). Le
   premier démarrage télécharge les images et les modèles : comptez 10 à
   20 minutes. Pour le suivre, lancez `cd /opt/kleia-toolkit && sudo
   docker compose logs -f embedding-model speaches` dans un autre
   terminal.
3. Le script attend que le domaine réponde en `https://` avec un
   certificat valide et que chaque service réponde à son `/health` (voir
   [Vérifier qu'elle répond](#verifier-qu-elle-repond)), puis affiche
   pour finir l'adresse et la clé d'API,
   qui restent dans `/opt/kleia-toolkit/.env`. Dans Kleia, ouvrez
   **Réglages › Boîte à outils Kleia** et saisissez-les comme pour un
   serveur. Si Let's Encrypt ne peut pas joindre la VM, le script s'arrête
   avec l'erreur de Caddy et l'adresse vers laquelle pointe le domaine :
   corrigez l'enregistrement A ou les ports, puis relancez-le. Si un
   service ne répond toujours pas au bout de 5 minutes, il s'arrête et
   indique lequel.

**Relancer le script ne change rien** tant que les réglages restent les
mêmes : aucun conteneur ne redémarre, aucun fichier ni règle de pare-feu
n'est réécrit. On peut le relancer à tout moment, même après une
exécution interrompue. Pour changer un réglage, passez son option (par
exemple `--docling-replicas 2`) : seul ce qu'il gouverne change. Pour
mettre à jour la boîte à outils, voir [plus bas](#mettre-a-jour-la-boite-a-outils).
`setup.sh --help` liste les options ; chacune a aussi sa variable
d'environnement.

À chaque exécution, le script mesure le MTU réseau de la VM, 1500 au
plus, et le donne au réseau des conteneurs (il affiche `Network MTU`).
Certains hébergeurs transportent moins que ce qu'annonce l'interface de
la VM, et avec un MTU trop grand les téléchargements restent bloqués. Si
le premier démarrage reste bloqué sur les modèles, passez une valeur plus
petite, par exemple `--mtu 1400` ; `--mtu auto` revient à la mesure. Si
la valeur change et que les conteneurs tournent, le script demande avant
de les redémarrer sur le nouveau réseau.

**Gérez la boîte à outils depuis `/opt/kleia-toolkit`.** Le script se lance
depuis la copie du dépôt, mais la boîte à outils qu'il démarre vit dans
`/opt/kleia-toolkit`, avec son `.env`. Lancez toutes les commandes
`docker compose` depuis ce dossier, par exemple :

```sh
cd /opt/kleia-toolkit
sudo docker compose ps
sudo docker compose logs -f gateway
```

Depuis la copie du dépôt, `docker compose` ne trouve pas de `.env` et
s'arrête sur `required variable KLEIA_TOOLKIT_REDIS_PASSWORD is missing a
value`.

Pour créer la VM avec la boîte à outils déjà installée, donnez à
l'hébergeur ces données utilisateur cloud-init. Sans terminal, le script
ne pose aucune question : passez le domaine, les autres réglages prennent
leur valeur par défaut.

```yaml
#cloud-config
packages: [git]
runcmd:
  - git clone https://github.com/EasyCraft888/kleia.git /opt/kleia-src
  - /opt/kleia-src/deploy/toolkit/setup.sh --non-interactive --domain toolkit.example.com
```

### Derrière un NAT

Certains hébergeurs louent des instances GPU derrière un NAT : vous
exposez un port de l'instance, et l'hébergeur lui attribue un port public
de son choix. Sur une instance GPU Hostinger, par exemple, vous ajoutez le
port 443 de la VM dans **Exposed services**, et il devient
`https://117.55.199.83:20001`. Let's Encrypt ne se connecte qu'aux ports
80 et 443 eux-mêmes : il ne peut donc pas vérifier le domaine de cette
façon.

Caddy obtient alors le certificat par votre fournisseur DNS : il prouve le
domaine avec un enregistrement TXT qu'il écrit par l'API du fournisseur.
Aucun port n'a besoin d'atteindre la VM pour cela.

1. Exposez le port 443 de la VM chez votre hébergeur et notez le port
   public attribué. Faites pointer l'enregistrement A du domaine vers
   l'adresse IP publique de l'instance, comme pour toute VM.
2. Chez votre fournisseur DNS, créez un jeton d'API qui peut modifier la
   zone DNS du domaine. Chez Hostinger : hPanel, **Profil › API**.
3. Lancez le script avec le port public et le fournisseur :

   ```sh
   sudo deploy/toolkit/setup.sh --public-port 20001 --dns-provider hostinger
   ```

   Il demande le jeton, qui reste dans `/opt/kleia-toolkit/.env`. La
   première exécution construit Caddy avec le module du fournisseur, ce
   qui prend quelques minutes. Le script attend ensuite le certificat et
   affiche l'adresse avec son port, par exemple
   `https://toolkit.example.com:20001`. Saisissez-la telle quelle dans
   Kleia.

Le script connaît `hostinger` et `cloudflare`. Un autre fournisseur
fonctionne si Caddy a un module pour lui sous `github.com/caddy-dns/` qui
se contente d'un seul jeton d'API. `--dns-module` désigne un autre module,
`chemin@version`. Si l'hébergeur attribue un autre port public à
l'instance après un redémarrage, relancez le script avec le nouveau port
et changez l'adresse dans Kleia.

### Envoyer les logs

Le script peut ajouter un conteneur [Vector](https://vector.dev) qui envoie
les logs de tous les conteneurs de la boîte à outils vers une destination.
Répondez oui à « Forward the toolkit's logs elsewhere with Vector? »,
choisissez la destination et donnez ses informations :

| Destination | Demandé |
|---|---|
| HTTP | l'URL où les logs sont envoyés (un objet JSON par ligne), et un jeton bearer s'il en faut un : Better Stack, Axiom, votre propre point d'entrée… |
| Grafana Loki | l'URL de Loki, puis un utilisateur et un mot de passe s'il en faut. Sur Grafana Cloud : l'URL de Loki, l'identifiant numérique de l'utilisateur et un jeton d'accès |
| Datadog | la clé d'API et le site (`datadoghq.com`, `datadoghq.eu`…) |

Chaque ligne porte le service (`gateway`, `docling`, `caddy`…), le
conteneur et le domaine de la boîte à outils dans `host`. Le jeton ou la
clé reste dans `/opt/kleia-toolkit/.env` et `/opt/kleia-toolkit/vector/`,
lisibles par root seulement.

Sans terminal, donnez la destination en options, par exemple
`--logs loki --logs-url https://… --logs-user 123456 --logs-token …`. Pour
passer à une autre destination, lancez le script avec `--logs` et la
nouvelle ; pour arrêter l'envoi, lancez-le avec `--logs none`.

Les logs de la conversion de documents et de la transcription peuvent
contenir les noms des fichiers qu'envoient vos utilisateurs : ne les
envoyez qu'à un service à qui vous confieriez ces noms.

## Modèle de transcription

La boîte à outils transcrit avec `deepdml/faster-whisper-large-v3-turbo-ct2` (Whisper
large-v3 turbo), sauf si vous nommez un autre modèle faster-whisper dans
`KLEIA_TOOLKIT_TRANSCRIPTION_MODEL` : dans `.env` sur cet ordinateur, dans
l'onglet **Environment** sur un serveur. La boîte à outils télécharge ce
modèle à son démarrage, avant de répondre. Rien ne change dans Kleia, qui
utilise toujours le modèle que sert la boîte à outils. Sur un petit serveur
sans GPU, `Systran/faster-whisper-small` transcrit plusieurs fois plus vite,
avec moins de précision.

## Modèle léger

La pile fait tourner un petit modèle, Qwen3 4B (environ 3 Go, téléchargé
une fois et vérifié), dans son propre llama-server, toujours chargé, quatre
appels à la fois. La passerelle le sert à Kleia, qui présélectionne alors
**Boîte à outils Kleia** dans **Réglages › Modèle léger** et active ses
petits plus (voir [Modèle léger](light-model.md)). Une boîte à outils
démarrée sans lui (`KLEIA_TOOLKIT_LIGHT_MODEL_URL` vide) n'en propose pas,
et les petits plus de Kleia restent désactivés tant que vous n'avez pas
choisi un autre modèle léger.

La passerelle garde chaque appel court : elle refuse un texte de plus de
2 000 tokens et limite chaque réponse à 150 tokens. Elle limite aussi les
appels par clé, 30 par minute par défaut : réglez
`KLEIA_TOOLKIT_LIGHT_MODEL_RATE` (appels par minute) dans `.env` pour le
changer. Les logs de la passerelle ne contiennent ni ce qui a été envoyé
au modèle léger ni ce qu'il a répondu.

## Index sémantique

Avec Qdrant, la passerelle héberge l'index sémantique de Kleia : choisissez
**Boîte à outils Kleia** comme stockage des vecteurs dans **Réglages ›
Recherche sémantique**. Sur cet ordinateur, démarrez la boîte à outils avec
`PROFILES=qdrant`, une fois (`task toolkit:up` enregistre alors
`KLEIA_TOOLKIT_QDRANT_URL` dans `.env` pour cela) ; sur un serveur, il est
toujours actif. Pour utiliser plutôt un Qdrant à vous, sur cet ordinateur
seulement (sur un serveur, la boîte à outils utilise toujours le sien),
réglez dans `.env` `KLEIA_TOOLKIT_QDRANT_URL` sur son adresse gRPC, et
`KLEIA_TOOLKIT_QDRANT_API_KEY` s'il a une clé ; les noms des collections
commencent par `KLEIA_TOOLKIT_QDRANT_COLLECTION` (`kleia` par défaut). Sans
Qdrant, Kleia indique « Cette boîte à outils Kleia n'héberge pas d'index
sémantique ».

La boîte à outils garde **un index par ordinateur** : chaque installation
de Kleia a son propre identifiant, et Kleia ne cherche que dans l'index de
cet ordinateur. L'identifiant sépare les ordinateurs, ce n'est pas un
secret : quiconque détient la clé de la boîte à outils pourrait nommer
l'identifiant d'un autre ordinateur, ne la confiez donc qu'à des personnes
avec qui vous partageriez le contenu indexé. Un ordinateur réinstallé, ou
dont le dossier de données de Kleia a été supprimé, démarre un nouvel
index : l'ancien reste sur le serveur, dans sa collection
`kleia-<identifiant>`, jusqu'à ce que vous l'y supprimiez.

## Vérifier qu'elle répond

La boîte à outils indique si elle fonctionne, et lequel de ses services
ne répond pas, à l'adresse `/health`, sans clé et depuis n'importe quelle
machine :

```sh
curl http://127.0.0.1:8766/health            # sur cet ordinateur
curl https://toolkit.example.com/health      # sur un serveur, à son adresse
```

```json
{ "status": "ok", "upstreams": { "docling": "ok", "embeddings": "ok", "pandoc": "ok", "qdrant": "ok", "redis": "ok", "speaches": "ok" } }
```

`status` vaut `ok` quand tous les services répondent (HTTP `200`), `down`
quand l'un d'eux ne répond pas (HTTP `503`) ; `upstreams` nomme celui à
regarder (`docker compose logs <nom>`). La réponse ne contient rien
d'autre : ni adresse, ni version, ni votre contenu. Un service qui
télécharge encore son modèle au premier démarrage est `down` jusqu'à ce
qu'il soit prêt.

Sur cet ordinateur, l'adresse est `http://127.0.0.1:8766/health`, un port
à part de celui qu'utilise Kleia ; sur un serveur, c'est l'adresse de la
boîte à outils suivie de `/health`, port public compris derrière un NAT
(`https://toolkit.example.com:20001/health`).

## L'utiliser dans Kleia

Ouvrez **Réglages › Boîte à outils Kleia** et gardez l'adresse
`http://127.0.0.1:8765`, celle par défaut, pour la boîte à outils de cet
ordinateur, ou saisissez l'adresse `https://` de votre serveur et sa clé
(voir [Configuration](configuration.md#boite-a-outils-kleia)). Choisissez
ensuite la boîte à outils Kleia pour les capacités voulues :
transcription, analyse de documents (**Réglages › Documents**, **Utiliser
la boîte à outils Kleia**), recherche sémantique (les embeddings, et le
stockage des vecteurs).

Si la boîte à outils ne tourne pas, Kleia le dit et n'envoie votre contenu
nulle part ailleurs. Si elle est occupée (trop de documents en attente, ou
plus de place pour un nouveau), Kleia indique « La boîte à outils Kleia est
occupée : réessayez dans quelques minutes. » et ne réessaie pas tout seul
(la recherche sémantique liste le document comme non indexé et le reprend
à son passage suivant) ; un document que la boîte à outils a mis plus de
30 minutes à lire a son propre message, tout comme un enregistrement
qu'elle a mis plus du double de la durée maximale à transcrire.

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
un long enregistrement avant Kleia. Sur un serveur, réglez-la dans
l'onglet **Environment** de Dokploy et redéployez.

Une boîte à outils lancée avec `KLEIA_TOOLKIT_API_KEY` demande cette clé :
saisissez-la dans le champ **Clé d’API** de la même section et enregistrez.
Kleia la garde dans le trousseau du système et ne l'envoie qu'à cette
adresse, par `https://`, ou par `http://` vers cet ordinateur seulement.

## Mettre à jour la boîte à outils

Une nouvelle version de Kleia peut demander une boîte à outils plus
récente. Kleia dit alors « Votre boîte à outils Kleia n’est plus à jour :
mettez-la à jour. » là où une capacité a échoué, n'envoie
rien à l'ancienne boîte à outils, et la section **Boîte à outils Kleia**
des réglages montre la version de la boîte à outils et la révision d'API
que demande cette version de Kleia.

Sur cet ordinateur, depuis le dossier du dépôt :

```sh
git pull
task toolkit:up
```

ou, sans Task :

```sh
git pull
docker compose up -d --build
```

Les deux lisent `.env` : l'index sémantique reste actif si vous l'avez
activé.

Sur un serveur, attendez que la nouvelle image de la passerelle soit
publiée, quelques minutes après l'arrivée du changement sur `main` (le
workflow **Gateway image** du dépôt), puis cliquez à nouveau sur **Deploy**
sur le service de la boîte à outils dans Dokploy : il récupère le dépôt et
télécharge à nouveau l'image de la passerelle. Laissez désactivé le
déploiement automatique de Dokploy à chaque push : il déploierait avant que
l'image existe et garderait l'ancienne passerelle. Avec une étiquette `:sha-…`, remplacez d'abord
`KLEIA_TOOLKIT_GATEWAY_IMAGE` par la plus récente.

Sur une VM à vous, une fois l'image publiée, relancez le script depuis le
dépôt mis à jour avec `--update`, qui télécharge les images plus récentes ;
il garde tous les réglages et les clés :

```sh
git pull
sudo deploy/toolkit/setup.sh --update
```

Les modèles restent téléchargés. Ouvrez ensuite **Réglages › Boîte à outils
Kleia** : elle indique « La boîte à outils répond. » une fois la nouvelle
passerelle lancée, et Kleia s'en sert dès l'appel suivant, sans
redémarrer.

## Confidentialité

**Sur cet ordinateur**, la boîte à outils reste sur l'ordinateur : son
adresse est liée à la boucle locale (`127.0.0.1`), aucune autre machine de
votre réseau ne peut la joindre, et Kleia ne demande aucun consentement
pour l'utiliser. Vos enregistrements, documents et notes ne quittent
jamais l'ordinateur.

**Sur un serveur**, ce que vous choisissez d'envoyer à la boîte à outils
quitte cet ordinateur, par `https://`, avec la clé. Kleia demande votre
accord avant de lui envoyer votre contenu, sauf si vous marquez la boîte à
outils comme de confiance. Sur le serveur, ce qui attend sa lecture et le
texte qui en est lu sont gardés en clair, sur le disque du serveur et dans
sa base de données : chiffrez le disque du serveur ou ses volumes Docker
si cela compte pour vous.

Ce que la boîte à outils garde, et combien de temps, dans les deux cas :

- un document ou un enregistrement est gardé sur le disque de la boîte à
  outils jusqu'à ce qu'il soit lu, puis supprimé ; celui que Kleia
  abandonne avant sa lecture (boîte à outils occupée, lecture annulée) est
  supprimé aussitôt, et celui dont l'envoi n'a jamais été terminé au bout
  d'une heure au plus ;
- le texte ou la transcription qui en est lu est gardé dans la base de
  données de la boîte à outils jusqu'à ce que Kleia le récupère,
  15 minutes au plus ; le fichier journal de la base (append-only) sur le
  disque de la boîte à outils peut le garder un peu plus longtemps,
  jusqu'à ce que la base compacte ce fichier ; la transcription d'un
  enregistrement trop long est abandonnée, jamais gardée ;
- l'index sémantique garde ce que Kleia a indexé, un index par ordinateur,
  jusqu'à ce que Kleia l'oublie ; l'index d'un ordinateur réinstallé reste
  jusqu'à ce que vous le supprimiez (voir
  [Index sémantique](#index-semantique)) ; l'identifiant d'un ordinateur
  nomme son index, ce n'est pas un secret ;
- les journaux de la boîte à outils ne nomment aucun document ni
  enregistrement et n'en contiennent aucun texte.

Les images et les modèles sont téléchargés depuis Docker Hub, GitHub, Quay
et Hugging Face la première fois ; ensuite, les services fonctionnent hors
ligne.
