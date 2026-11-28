# Self-hosted toolkit

The Kleia toolkit is a set of services you run on your own computer with
Docker. It gives Kleia three capabilities without sending anything to an
online service:

- **transcription** of recordings and meetings (faster-whisper, model
  `Systran/faster-whisper-small`);
- **document analysis**: PDFs, scans, images and Office documents turned
  into text, with OCR (docling), and EPUB books split into chapters
  (pandoc);
- **embeddings** for semantic search (the granite multilingual model, the
  same one Kleia uses on this computer), and, with the `qdrant` profile,
  the **semantic index** itself.

The three are reached through one address, `http://127.0.0.1:8765`, where
the toolkit's gateway answers Kleia over gRPC.

A document or a recording is sent to the toolkit in small pieces, then
read or transcribed in its turn, one at a time: a long document can take
several minutes (Kleia waits up to 30 minutes), a long recording longer
(Kleia waits up to twice the longest recording it accepts, two hours
with the default of 60 minutes). Behind the gateway, a small database
(Redis) keeps track of the work in progress, and a disk volume holds the
files until they are read.

## Before you start

- [Docker](https://docs.docker.com/get-docker/) with Docker Compose
  (Docker Desktop on macOS and Windows).
- A copy of the Kleia repository, for its `compose.yaml` file and its
  `toolkit/` folder.
- About **12 GB of free disk space**: about 11 GB of images and 850 MB of
  models, downloaded once, plus room for the documents waiting to be read
  (2 GB at most by default, `KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`).
- About **4 GB of memory** for the stack once it has worked; large
  documents need more. Give Docker at least 8 GB.

## Start it

From the repository folder:

```sh
task toolkit:up
```

or, without Task:

```sh
docker compose up -d
```

The first start builds the gateway, downloads the images and the models,
and can take a while. `task toolkit:up` also writes a random password for
the toolkit's database into the `.env` file of the repository folder, once;
with `docker compose` alone, set `KLEIA_TOOLKIT_REDIS_PASSWORD` yourself. To check that the toolkit answers, open the **Kleia
toolkit** section of the settings: it says "The toolkit answers." once the
gateway is up (see [Configuration](configuration.md#kleia-toolkit)). To stop the toolkit, run `task toolkit:down` (or
`docker compose down`): the models stay downloaded for the next start.

## Optional services

Three more services can be started with the toolkit, each on this computer
only:

| Profile | Service | Address |
| --- | --- | --- |
| `qdrant` | [Qdrant](https://qdrant.tech), a search engine for [semantic search](semantic-search.md) | `http://127.0.0.1:6334` (gRPC) |
| `ollama` | [Ollama](https://ollama.com), local language models | `http://127.0.0.1:11434` |
| `searxng` | [SearXNG](https://docs.searxng.org), for [web search](web-search.md), JSON output on | `http://127.0.0.1:8888` |

Name the ones you want:

```sh
PROFILES="qdrant searxng" task toolkit:up
docker compose --profile qdrant --profile searxng up -d
```

With `qdrant`, the toolkit's gateway hosts the semantic index on it: choose
**Kleia toolkit** as the vector store in **Settings › Semantic search** (see
[below](#the-semantic-index)). Its address also lets Kleia use it directly,
as the **Qdrant** store. Give Ollama to Kleia as a provider, and SearXNG in
the web search settings.

## The semantic index

Started with the `qdrant` profile, the gateway hosts Kleia's semantic
index (`task toolkit:up` sets `KLEIA_TOOLKIT_QDRANT_URL` for it). On a
server, set `KLEIA_TOOLKIT_QDRANT_URL` to Qdrant's gRPC address, and
`KLEIA_TOOLKIT_QDRANT_API_KEY` if it has a key; the collections' names
start with `KLEIA_TOOLKIT_QDRANT_COLLECTION` (`kleia` by default). Without
it, Kleia says "This Kleia toolkit does not host a semantic index".

The toolkit keeps **one index per computer**: each installation of Kleia
has its own id, and Kleia searches only this computer's index. The id
separates computers, it is not a credential: anyone holding the toolkit's
key could name another computer's id, so give that key only to people you
would share the indexed content with. A computer reinstalled, or whose Kleia data folder was deleted,
starts a new index: the old one stays on the server, in its collection
`kleia-<id>`, until you delete it there.

## Use it in Kleia

Open **Settings › Kleia toolkit** and keep the address
`http://127.0.0.1:8765`, the default (see
[Configuration](configuration.md#kleia-toolkit)). Then choose the Kleia toolkit for the
capabilities you want: transcription, document analysis, semantic search
(the embeddings, and the vector store).

If the toolkit is not running, Kleia says so and does not send your content
anywhere else. If it is busy (too many documents waiting, or no room left
for a new one), Kleia says "The Kleia toolkit is busy: try again in a few
minutes." and does not retry by itself (the semantic search lists the
document as not indexed and tries it again at its next pass); a document the toolkit took more
than 30 minutes to read gets its own message, and so does a recording it
took more than twice the duration limit to transcribe.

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
recording before Kleia does.

A toolkit started with `KLEIA_TOOLKIT_API_KEY` requires that key: type it
in the **API key** field of the same section and save (see
[Configuration](configuration.md#kleia-toolkit)). Kleia keeps it in the
system keychain and sends it to that address only, over `https://`, or
over `http://` to this computer only. The toolkit on this computer needs
none.

## Update the toolkit

A new version of Kleia may need a newer toolkit. Kleia then says "Your
Kleia toolkit is out of date: update it on your server." where a capability
failed, sends nothing to the old toolkit, and the **Kleia toolkit** section
of the settings shows the toolkit's version and the API revision this
version of Kleia needs.

To update the toolkit, from the repository folder on the computer that
runs it:

```sh
git pull
task toolkit:up
```

or, without Task:

```sh
git pull
docker compose pull && docker compose up -d --build
```

The models stay downloaded. Then open **Settings › Kleia toolkit**: it says
"The toolkit answers." once the new gateway is up, and Kleia uses it at the
next call, without restarting.

## Privacy

The toolkit you start with `task toolkit:up` stays on this computer: its
address is bound to the loopback (`127.0.0.1`), so no other machine on your
network can reach it, and Kleia asks no consent to use it. Your recordings,
documents and notes never leave the computer. A toolkit you run on another
computer is reached with an API key, and Kleia asks your consent before
sending it your content.

What the toolkit keeps, and for how long:

- a document or a recording is kept on the toolkit's disk until it is
  read or transcribed, then deleted; one Kleia gives up before it is read
  (the toolkit busy, a read cancelled) is deleted at once, and one whose
  sending was never completed after 1 hour at most;
- the text read from it, or its transcript, is kept in the toolkit's
  database until Kleia collects it, 15 minutes at most; the database's
  append-only file on the toolkit's disk may hold it a while longer, until
  the database compacts that file; the transcript of a recording over the
  duration limit is dropped, never kept;
- the toolkit's logs name no document nor recording and hold none of
  their text.

The images and the models are downloaded from Docker Hub, GitHub, Quay and
Hugging Face the first time; after that, the services work offline. SearXNG,
when you start it, sends your web searches to the search engines, as any web
search does.
