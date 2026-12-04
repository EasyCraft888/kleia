# Self-hosted toolkit

The Kleia toolkit is a set of services you run yourself with Docker, on
your own computer or on a server of yours. It gives Kleia these
capabilities without sending anything to an online service:

- **transcription** of recordings and meetings (faster-whisper, model
  `deepdml/faster-whisper-large-v3-turbo-ct2` by default, see
  [below](#transcription-model));
- **document analysis**: PDFs, scans, images and Office documents turned
  into text, with OCR (docling), and EPUB books split into chapters
  (pandoc). The toolkit is Kleia's only reader of documents: without it,
  Kleia reads a PDF or an image only through a model that takes it as an
  attachment (see [Documents](documents.md));
- **embeddings** for semantic search (the granite multilingual model, the
  same one Kleia uses on this computer), and, with Qdrant, the **semantic
  index** itself.

They are all reached through one address, where the toolkit's gateway
answers Kleia over gRPC: `http://127.0.0.1:8765` on this computer, or
`https://` and your domain on a server.

A document or a recording is sent to the toolkit in small pieces, then
read in its turn: a long one can take several minutes (Kleia waits up to
30 minutes for a document, twice `max_audio_minutes` for a recording).
Behind the gateway, a small database (Redis) keeps track of the work in
progress, and a disk volume holds what was sent until it is read.

## Before you start

On this computer or on a server:

- [Docker](https://docs.docker.com/get-docker/) with Docker Compose
  (Docker Desktop on macOS and Windows).
- A copy of the Kleia repository, for its `compose.yaml` file and its
  `toolkit/` folder (on a server, Dokploy fetches it from Git).
- About **13 GB of free disk space**: about 11 GB of images and 2.3 GB
  of models, downloaded once, plus room for what waits to be read (2 GB at
  most by default, `KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`).
- About **4 GB of memory** for the stack once it has worked; large
  documents need more. Give Docker at least 8 GB.

On a server, also:

- with Dokploy: [Dokploy](https://dokploy.com) installed, with its
  Traefik answering on ports 80 and 443; on a VM of your own: Ubuntu
  22.04 or 24.04, with ports 80 and 443 open to the Internet;
- a domain name whose DNS you can edit;
- a server with **4 vCPU and 8 GB of memory**, no GPU needed. Without a
  GPU, everything runs on the processor: a PDF page takes seconds, and a
  one-hour recording takes minutes to transcribe, tens of minutes on a
  small server. With an NVIDIA GPU, add `compose.gpu.yaml` (see below):
  documents and recordings then go many times faster.

## On this computer

From the repository folder:

```sh
task toolkit:up
```

The first start builds the gateway, downloads the images and the models,
and can take a while. `task toolkit:up` also writes a random password for
the toolkit's database into the `.env` file of the repository folder, once,
and keeps it at the next starts. The toolkit on this computer needs no API
key: its address is bound to the loopback (`127.0.0.1`), so no other
machine can reach it.

To host the semantic index too, start it once with the `qdrant` profile:

```sh
PROFILES=qdrant task toolkit:up
```

`task toolkit:up` saves that choice into `.env`
(`COMPOSE_PROFILES=qdrant` and `KLEIA_TOOLKIT_QDRANT_URL=http://qdrant:6334`):
the next starts keep the semantic index, with or without Task. To turn it
off, stop the toolkit and start it again with `PROFILES=none`, which
removes these two lines from `.env`:

```sh
task toolkit:down
PROFILES=none task toolkit:up
```

Without Task, write the variables into the `.env` file of the repository
folder yourself: `KLEIA_TOOLKIT_REDIS_PASSWORD` (any long random value, for
instance from `openssl rand -hex 32`), and for the semantic index the two
lines above. Docker Compose reads `.env` at every start:

```sh
docker compose up -d --build
```

To check that the toolkit answers, open the **Kleia toolkit** section of
the settings: it says "The toolkit answers." once the gateway is up (see
[Configuration](configuration.md#kleia-toolkit)). To stop the toolkit, run
`task toolkit:down` (or `docker compose down`): the models stay downloaded
for the next start.

The toolkit's Qdrant has no address of its own: Kleia reaches it only
through the gateway, as the **Kleia toolkit** store (see
[The semantic index](#the-semantic-index)). The toolkit runs no web search
engine.

## On a server (Dokploy)

On a server, the toolkit runs behind Dokploy's Traefik, which serves it
over `https://` on your domain, and requires an API key. The semantic
index is always on. Its two compose files are `compose.yaml`, the same as
on this computer, and `compose.dokploy.yaml`, which only adds the domain,
the key and the proxy's network, and runs the published gateway image
instead of building it.

1. In Dokploy, create a **Compose** service from Git: the Kleia
   repository, its branch, and the compose path `./compose.yaml`. Then
   make Dokploy deploy the two files together: in the service's
   **Advanced** tab, set the command to

   ```sh
   compose -p <the service's app name> -f ./compose.yaml -f ./compose.dokploy.yaml up -d --pull always --remove-orphans
   ```

   On a server with an NVIDIA GPU, add `-f ./compose.gpu.yaml` after
   `compose.dokploy.yaml`: document conversion, transcription and
   embeddings then run on the GPU. The server needs the NVIDIA driver and
   the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html)
   set up for Docker; `docker run --rm --gpus all ubuntu nvidia-smi` must
   show the GPU.

2. In the **Environment** tab, set four variables:

   ```sh
   KLEIA_TOOLKIT_GATEWAY_IMAGE=easycraft/kleia-toolkit-gateway:latest
   KLEIA_TOOLKIT_DOMAIN=toolkit.example.com
   KLEIA_TOOLKIT_API_KEY=<the output of: openssl rand -hex 32>
   KLEIA_TOOLKIT_REDIS_PASSWORD=<the output of: openssl rand -hex 32>
   ```

   The key needs at least 32 characters: the gateway refuses to start
   with a shorter one. None of the four has a default: a deployment
   without them stops and names the missing one. The image is the one
   Kleia's project publishes on Docker Hub once its tests pass on `main`;
   `:latest` follows it, a `:sha-…` tag pins one version.
3. Add **no domain** in Dokploy's **Domains** tab: `compose.dokploy.yaml`
   already tells Traefik where the toolkit is, and serves it over HTTP/2,
   which gRPC needs.
4. At your DNS provider, add an **A record** from the domain to the
   server's IP address, then **Deploy**. The first deployment downloads
   the gateway's image, the other images and the models; Traefik gets the
   domain's certificate from Let's Encrypt.
5. In Kleia, open **Settings › Kleia toolkit**: type the address
   `https://toolkit.example.com` and the key in **API key**, then **Save**
   (see [Configuration](configuration.md#kleia-toolkit)). The section says
   "The toolkit answers." once everything works.
6. After you update Kleia, redeploy the toolkit too (see
   [below](#update-the-toolkit)): a new version of Kleia may need a newer
   gateway.

The key protects everything but the gateway's health check and its
version, which anyone reaching the domain can read. Give the key only to
people you would share your content with.

## On a VM of your own

Without Dokploy, one script sets up the toolkit on any Ubuntu 22.04 or
24.04 VM, from any cloud, with or without an NVIDIA GPU. It installs
Docker and, when the VM has an NVIDIA GPU, the NVIDIA driver and Container
Toolkit; it then starts `compose.yaml` with `compose.vm.yaml` (and
`compose.gpu.yaml` on a GPU) in `/opt/kleia-toolkit`. A Caddy server in
the stack gets the domain's certificate from Let's Encrypt and serves the
toolkit over `https://`. The semantic index is always on, and an API key
is required.

1. At your DNS provider, add an **A record** from the domain to the VM's
   IP address, and open ports 80 and 443 in the cloud's firewall. Let's
   Encrypt needs both before the first start.
2. On the VM, as root, from a copy of the Kleia repository:

   ```sh
   deploy/toolkit/setup.sh --domain toolkit.example.com \
     --image <the published gateway image>:latest
   ```

   The image is the one Kleia's project publishes on Docker Hub (see
   [On a server](#on-a-server-dokploy)). If the NVIDIA driver needs a
   restart, the script restarts the VM and finishes by itself
   (`journalctl -u kleia-toolkit-setup` follows it). The first start
   downloads the images and the models: count 10 to 20 minutes.
3. The script ends by printing the address and the API key, which stay in
   `/opt/kleia-toolkit/.env`. In Kleia, open **Settings › Kleia toolkit**
   and type them as on a server.

To create the VM with the toolkit already set up, give the cloud this
cloud-init user data:

```yaml
#cloud-config
runcmd:
  - git clone <the Kleia repository> /opt/kleia-src
  - /opt/kleia-src/deploy/toolkit/setup.sh --domain toolkit.example.com --image <the published gateway image>:latest
```

Document conversion is the slowest step under load. To convert several
documents at once, run more docling containers:
`--docling-replicas 2` (or more); the toolkit then sends that many
documents at once, each to the least busy container. On a GPU, each
container loads its own models into the GPU's memory: check with
`nvidia-smi` that there is room before adding one.

Other options: `--transcription-model` (see
[Transcription model](#transcription-model)), `--no-gpu` to stay on the
processor, `--no-firewall` to leave the VM's firewall (ufw) alone.
`setup.sh --help` lists them.

## Transcription model

The toolkit transcribes with `deepdml/faster-whisper-large-v3-turbo-ct2` (Whisper large-v3
turbo) unless you name another faster-whisper model in
`KLEIA_TOOLKIT_TRANSCRIPTION_MODEL`: in `.env` on this computer, in the
**Environment** tab on a server. The toolkit downloads that model when it
starts, before it answers. Nothing changes in Kleia, which always uses the
model the toolkit serves. On a small server without a GPU,
`Systran/faster-whisper-small` transcribes several times faster, with
less accuracy.

## The semantic index

With Qdrant, the gateway hosts Kleia's semantic index: choose **Kleia
toolkit** as the vector store in **Settings › Semantic search**. On this
computer, start the toolkit once with `PROFILES=qdrant` (`task toolkit:up`
then saves `KLEIA_TOOLKIT_QDRANT_URL` for it into `.env`); on a server, it
is always on. To use a Qdrant of your own instead, on this computer only
(on a server, the toolkit always uses its own), set in `.env`
`KLEIA_TOOLKIT_QDRANT_URL` to its gRPC address, and
`KLEIA_TOOLKIT_QDRANT_API_KEY` if it has a key; the collections' names
start with `KLEIA_TOOLKIT_QDRANT_COLLECTION` (`kleia` by default). Without
Qdrant, Kleia says "This Kleia toolkit does not host a semantic index".

The toolkit keeps **one index per computer**: each installation of Kleia
has its own id, and Kleia searches only this computer's index. The id
separates computers, it is not a credential: anyone holding the toolkit's
key could name another computer's id, so give that key only to people you
would share the indexed content with. A computer reinstalled, or whose
Kleia data folder was deleted, starts a new index: the old one stays on
the server, in its collection `kleia-<id>`, until you delete it there.

## Use it in Kleia

Open **Settings › Kleia toolkit** and keep the address
`http://127.0.0.1:8765`, the default, for the toolkit on this computer, or
type your server's `https://` address and its key (see
[Configuration](configuration.md#kleia-toolkit)). Then choose the Kleia
toolkit for the capabilities you want: transcription, document analysis
(**Settings › Documents**, **Use the Kleia toolkit**), semantic search (the
embeddings, and the vector store).

If the toolkit is not running, Kleia says so and does not send your content
anywhere else. If it is busy (too many documents waiting, or no room left
for a new one), Kleia says "The Kleia toolkit is busy: try again in a few
minutes." and does not retry by itself (the semantic search lists the
document as not indexed and tries it again at its next pass); a document
the toolkit took more than 30 minutes to read gets its own message, and so
does a recording it took more than twice the duration limit to transcribe.

A recording goes to the toolkit whole, never cut. With ffmpeg installed,
Kleia sends a video's sound alone, compressed without loss (FLAC), so
its picture never leaves your computer; a recording the toolkit takes as
it is (MP3, M4A, WAV…) goes as it is. The toolkit refuses a recording
over its own size limit, 256 MiB by default
(`KLEIA_TOOLKIT_AUDIO_MAX_BYTES` on the toolkit's side), and one longer
than the duration limit of your settings, even when no ffmpeg measured
it on your computer.

If you raise the duration limit of recordings (`max_audio_minutes`, see
[Configuration](configuration.md)) above 60 minutes, raise the toolkit's
own limit too: `KLEIA_TOOLKIT_SPEACHES_TIMEOUT` (115 minutes by default)
must stay below twice your limit, or the toolkit gives up on a long
recording before Kleia does. On a server, set it in Dokploy's
**Environment** tab and deploy again.

A toolkit started with `KLEIA_TOOLKIT_API_KEY` requires that key: type it
in the **API key** field of the same section and save. Kleia keeps it in
the system keychain and sends it to that address only, over `https://`, or
over `http://` to this computer only.

## Update the toolkit

A new version of Kleia may need a newer toolkit. Kleia then says "Your
Kleia toolkit is out of date: update it." where a capability failed, sends nothing to the old toolkit, and the **Kleia toolkit** section
of the settings shows the toolkit's version and the API revision this
version of Kleia needs.

On this computer, from the repository folder:

```sh
git pull
task toolkit:up
```

or, without Task:

```sh
git pull
docker compose up -d --build
```

Both read `.env`: the semantic index stays on if you turned it on.

On a server, wait until the new gateway image is published, a few minutes
after the change reaches `main` (the repository's **Gateway image**
workflow), then click **Deploy** again on the toolkit's service in Dokploy:
it fetches the repository and pulls the gateway's image again. Leave
Dokploy's automatic deployment on push off: it would deploy before the
image exists and keep the older gateway.
With a `:sha-…` tag, change `KLEIA_TOOLKIT_GATEWAY_IMAGE` to the newer tag
first.

On a VM of your own, once the image is published, run the script again
from the updated repository; it keeps the domain, the image and the keys:

```sh
git pull
deploy/toolkit/setup.sh
```

The models stay downloaded. Then open **Settings › Kleia toolkit**: it says
"The toolkit answers." once the new gateway is up, and Kleia uses it at the
next call, without restarting.

## Privacy

**On this computer**, the toolkit stays on the computer: its address is
bound to the loopback (`127.0.0.1`), so no other machine on your network
can reach it, and Kleia asks no consent to use it. Your recordings,
documents and notes never leave the computer.

**On a server**, what you choose to send to the toolkit leaves this
computer, over `https://`, with the key. Kleia asks your consent before
sending it your content, unless you mark the toolkit as trusted. On the
server, what waits to be read and the text read from it are kept in clear,
on the server's disk and in its database: encrypt the server's disk or its
Docker volumes if that matters to you.

What the toolkit keeps, and for how long, in both cases:

- a document or a recording is kept on the toolkit's disk until it is
  read, then deleted; one Kleia gives up before it is read (the toolkit
  busy, a read cancelled) is deleted at once, and one whose sending was
  never completed after 1 hour at most;
- the text or the transcript read from it is kept in the toolkit's
  database until Kleia collects it, 15 minutes at most; the database's
  append-only file on the toolkit's disk may hold it a while longer, until
  the database compacts that file; the transcript of a recording over the
  duration limit is dropped, never kept;
- the semantic index keeps what Kleia indexed, one index per computer,
  until Kleia forgets it; the index of a computer reinstalled stays until
  you delete it (see [The semantic index](#the-semantic-index)); a
  computer's id names its index, it is not a credential;
- the toolkit's logs name no document nor recording and hold none of
  their text.

The images and the models are downloaded from Docker Hub, GitHub, Quay and
Hugging Face the first time; after that, the services work offline.
