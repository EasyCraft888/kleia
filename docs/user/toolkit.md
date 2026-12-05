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
  index** itself;
- a **light model** (Qwen3 4B) for the small extras: the suggestion of your
  next message, the titles of your conversations and the summary of a
  command to confirm (see [Light model](light-model.md) and
  [below](#the-light-model)).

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

## On a GPU VM of your own

Without Dokploy, one script sets up the toolkit on any Ubuntu 22.04 or
24.04 VM, from any cloud, with or without an NVIDIA GPU. It installs
Docker and, when the VM uses its NVIDIA GPU, the NVIDIA driver and
Container Toolkit; it then starts `compose.yaml` with `compose.vm.yaml`
(and `compose.gpu.yaml` on a GPU) in `/opt/kleia-toolkit`. A Caddy server
in the stack gets the domain's certificate from Let's Encrypt and serves
the toolkit over `https://`. The semantic index is always on, and an API
key is required.

1. At your DNS provider, add an **A record** from the domain to the VM's
   IP address, and open ports 80 and 443 in the cloud's firewall. Let's
   Encrypt needs both before the first start: it reaches the VM on ports
   80 and 443 themselves. If the cloud puts the VM behind a NAT and maps
   other public ports to them (such as `:20001`), see
   [Behind a NAT](#behind-a-nat).
2. On the VM, get the repository and run the script as root:

   ```sh
   sudo apt-get update
   sudo apt-get install -y git
   git clone https://github.com/EasyCraft888/kleia.git
   cd kleia
   sudo deploy/toolkit/setup.sh
   ```

   While the repository is private, `git clone` asks for a GitHub user
   name and, in place of the password, a personal access token that can
   read the repository.

   Then answer the script's questions. It asks only for the settings it
   does not know yet, each with a default in brackets (Enter keeps it):

   - **Toolkit domain**: the domain of the A record from step 1. It has
     no default.
   - **Public port**: keep 443, unless the cloud maps another public port
     to the VM's 443 (see [Behind a NAT](#behind-a-nat)).
   - **Gateway image**: the toolkit's server, as Kleia's project
     publishes it on Docker Hub once its tests pass on `main`. Keep the
     default unless you publish your own image.
   - **Docling replicas**: how many documents the toolkit converts at
     once. Conversion is the slowest step under load: with more
     containers, the toolkit sends each document to the least busy one.
     On a GPU, each container loads its own models into the GPU's
     memory: check with `nvidia-smi` that there is room before adding
     one.
   - **Transcription model**: the faster-whisper model that transcribes
     audio (see [Transcription model](#transcription-model)).
   - **Use the NVIDIA GPU?**: asked only when the VM has an NVIDIA GPU.
     Yes installs the driver and the Container Toolkit and runs
     conversion, transcription and embeddings on the GPU; no keeps them
     on the processor.
   - **Let the script manage the firewall?**: yes turns on ufw with only
     SSH, 80 and 443 open. Answer no if you manage the VM's firewall
     yourself.
   - **Forward the toolkit's logs elsewhere with Vector?**: no keeps the
     logs on the VM. Yes asks for the destination and its details (see
     [Forward the logs](#forward-the-logs)).

   It saves every answer in `/opt/kleia-toolkit/.env` and never asks it
   again.

   If the NVIDIA driver needs a restart, the script restarts the VM and
   finishes by itself (`journalctl -u kleia-toolkit-setup` follows it).
   The first start downloads the images and the models: count 10 to 20
   minutes. To follow it, run `cd /opt/kleia-toolkit && sudo docker
   compose logs -f embedding-model speaches` in another terminal.
3. The script waits until the domain answers over `https://` with a valid
   certificate and every service answers at its `/health` (see
   [Check that it answers](#check-that-it-answers)), then ends by
   printing the address and the API key, which
   stay in `/opt/kleia-toolkit/.env`. In Kleia, open **Settings › Kleia
   toolkit** and type them as on a server. If Let's Encrypt cannot reach
   the VM, the script stops with Caddy's error and the address the domain
   points to: fix the A record or the ports, then run it again. If a
   service still does not answer after 5 minutes, it stops and names it.

**Running the script again changes nothing** as long as the settings stay
the same: no container restarts, and no file or firewall rule is
rewritten. It is safe to run at any time, even after an interrupted run.
To change a setting, pass its option (for example
`--docling-replicas 2`): only what it governs changes. To update the
toolkit, see [below](#update-the-toolkit). `setup.sh --help` lists the
options; each one also has an environment variable.

On every run, the script measures the network MTU of the VM, at most
1500, and gives it to the containers' network (it prints `Network MTU`).
Some clouds carry less than the VM's interface reports, and with too
large an MTU the downloads hang. If the first start still stays stuck on
the models, pass a smaller value, for example `--mtu 1400`; `--mtu auto`
goes back to the measure. When the value changes and the containers are
running, the script asks before restarting them on the new network.

**Manage the toolkit from `/opt/kleia-toolkit`.** The script runs from the
repository's checkout, but the toolkit it starts lives in
`/opt/kleia-toolkit`, with its `.env`. Run every `docker compose` command
there, for example:

```sh
cd /opt/kleia-toolkit
sudo docker compose ps
sudo docker compose logs -f gateway
```

From the checkout, `docker compose` finds no `.env` and stops on
`required variable KLEIA_TOOLKIT_REDIS_PASSWORD is missing a value`.

To create the VM with the toolkit already set up, give the cloud this
cloud-init user data. Without a terminal the script asks nothing: pass the
domain, and the other settings take their defaults.

```yaml
#cloud-config
packages: [git]
runcmd:
  - git clone https://github.com/EasyCraft888/kleia.git /opt/kleia-src
  - /opt/kleia-src/deploy/toolkit/setup.sh --non-interactive --domain toolkit.example.com
```

### Behind a NAT

Some clouds rent GPU instances behind a NAT: you expose a port of the
instance, and the cloud gives it a public port of its choosing. On a
Hostinger GPU instance, for example, you add the VM's port 443 under
**Exposed services**, and it becomes `https://117.55.199.83:20001`. Let's
Encrypt connects only to ports 80 and 443 themselves, so it cannot check
the domain this way.

Caddy then gets the certificate through your DNS provider instead: it
proves the domain with a TXT record it writes through the provider's API.
No port needs to reach the VM for that.

1. Expose the VM's port 443 at your cloud and note the public port it
   gets. Point the domain's A record to the instance's public IP address,
   as on any VM.
2. At your DNS provider, create an API token that can edit the domain's
   DNS zone. On Hostinger: hPanel, **Profile › API**.
3. Run the script with the public port and the provider:

   ```sh
   sudo deploy/toolkit/setup.sh --public-port 20001 --dns-provider hostinger
   ```

   It asks for the token, which stays in `/opt/kleia-toolkit/.env`. The
   first run builds Caddy with the provider's module, which takes a few
   minutes. It then waits for the certificate and prints the address with
   its port, for example `https://toolkit.example.com:20001`. Type it in
   Kleia as it is.

`hostinger` and `cloudflare` are known to the script. Another provider
works if Caddy has a module for it under `github.com/caddy-dns/` that
takes a single API token. `--dns-module` names another module,
`path@version`. If the cloud gives the instance another public port after
a restart, run the script again with the new port and change the address
in Kleia.

### Forward the logs

The script can add a [Vector](https://vector.dev) container that sends the
logs of every container of the toolkit to one destination. Answer yes to
"Forward the toolkit's logs elsewhere with Vector?", then pick the
destination and give its details:

| Destination | Asked for |
|---|---|
| HTTP | the URL the logs are posted to (one JSON object per line), and a bearer token if it needs one: Better Stack, Axiom, your own endpoint… |
| Grafana Loki | the Loki URL, then a user and a password if it needs them. On Grafana Cloud: the Loki URL, the numeric user ID, and an access token |
| Datadog | the API key and the site (`datadoghq.com`, `datadoghq.eu`…) |

Each line carries the service (`gateway`, `docling`, `caddy`…), the
container and the toolkit's domain as `host`. The token or key stays in
`/opt/kleia-toolkit/.env` and `/opt/kleia-toolkit/vector/`, readable by
root only.

Without a terminal, give the destination as options, for example
`--logs loki --logs-url https://… --logs-user 123456 --logs-token …`. To
switch to another destination, run the script with `--logs` and the new
one; to stop forwarding, run it with `--logs none`.

The logs of document conversion and transcription can hold the names of
the files your users send: forward them only to a service you would trust
with those names.

## Transcription model

The toolkit transcribes with `deepdml/faster-whisper-large-v3-turbo-ct2` (Whisper large-v3
turbo) unless you name another faster-whisper model in
`KLEIA_TOOLKIT_TRANSCRIPTION_MODEL`: in `.env` on this computer, in the
**Environment** tab on a server. The toolkit downloads that model when it
starts, before it answers. Nothing changes in Kleia, which always uses the
model the toolkit serves. On a small server without a GPU,
`Systran/faster-whisper-small` transcribes several times faster, with
less accuracy.

## The light model

The stack runs a small model, Qwen3 4B (about 3 GB, downloaded once and
checked), in its own llama-server, always loaded, four calls at a time.
The gateway serves it to Kleia, which then preselects **Kleia toolkit** in
**Settings › Light model** and turns its extras on (see
[Light model](light-model.md)). A toolkit started without it
(`KLEIA_TOOLKIT_LIGHT_MODEL_URL` empty) does not offer one, and Kleia's
extras stay off until you choose another light model.

The gateway keeps each call short: it refuses a text over 2,000 tokens and
caps each answer at 150 tokens. It also limits the calls per key, 30 a
minute by default: set `KLEIA_TOOLKIT_LIGHT_MODEL_RATE` (calls per minute)
in `.env` to change it. The gateway's logs hold neither what was sent to
the light model nor what it answered.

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

## Check that it answers

The toolkit tells whether it is up, and which of its services is not, at
`/health`, without a key and from any machine:

```sh
curl http://127.0.0.1:8766/health            # on this computer
curl https://toolkit.example.com/health      # on a server, at its address
```

```json
{ "status": "ok", "upstreams": { "docling": "ok", "embeddings": "ok", "pandoc": "ok", "qdrant": "ok", "redis": "ok", "speaches": "ok" } }
```

`status` is `ok` when every service answers (HTTP `200`), `down` when one
does not (HTTP `503`); `upstreams` names the one to look at
(`docker compose logs <name>`). The answer holds nothing else: no
address, no version, none of your content. A service still downloading
its model at the first start is `down` until it is ready.

On this computer the address is `http://127.0.0.1:8766/health`, a port of
its own beside the one Kleia uses; on a server it is the toolkit's
address followed by `/health`, the public port included behind a NAT
(`https://toolkit.example.com:20001/health`).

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
from the updated repository with `--update`, which pulls the newer images;
it keeps every setting and the keys:

```sh
git pull
sudo deploy/toolkit/setup.sh --update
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
