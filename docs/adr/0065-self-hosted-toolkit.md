# 0065 – Self-hosted Kleia toolkit

- Status: accepted (supersedes in part [0057](0057-provider-choice-per-capability.md));
  superseded in part by [0084](0084-toolkit-gateway-over-grpc.md) (one
  gateway over gRPC instead of the HTTP routes behind a proxy; a key for
  the toolkit)
- Date: 2026-11-26

## Context

[ADR 0057](0057-provider-choice-per-capability.md) made the Kleia toolkit
the default offer for `transcription`, `document_analysis` and
`embedding`, sold with the Kleia account: an entry of kind `kleia` in
`Settings.Providers` (#379), authenticated with the account credential
"never with a key of its own". That ties the three capabilities to the
Kleia server, the account (E33) and the credits gateway (E34), none of
which exists yet. Meanwhile the parts the toolkit is made of are open
services the user can run: docling-serve, an OpenAI-compatible
transcription server (speaches, faster-whisper) and `llama-server
--embeddings`. Kleia already has a client for each (E38-8, E38-2,
E38-10).

## Decision

**The toolkit is first a stack the user runs, reached through an
endpoint.** The Kleia toolkit is a Docker Compose stack published with the
repository (E38-20), on the user's machine. Kleia reaches it through one
endpoint of kind `kleia_toolkit` (`ports.KleiaToolkit`), like the `qdrant`
endpoint of the vector store: a base URL in the settings, not an entry of
`Settings.Providers`. It is independent of the Kleia account and the
gateway.

```yaml
toolkit:
  url: http://127.0.0.1:8765   # the default, the E38-20 stack
  trusted: false
```

`Settings.Toolkit` (`ports.ToolkitSettings{URL, Trusted}`) holds it. An
empty URL is the default, `ports.DefaultToolkitURL`
(`http://127.0.0.1:8765`). The URL is checked at the boundary
(`settings.invalid_url`).

**One base URL, three standard APIs.** The toolkit serves, under its base
URL:

| Route | API | Capability |
|---|---|---|
| `POST /v1/audio/transcriptions` | OpenAI transcription (`verbose_json`) | `transcription` |
| `POST /v1/embeddings` | OpenAI embeddings | `embedding` |
| `POST /v1/convert/file` | docling-serve | `document_analysis` |
| `GET /health` | `200` when the stack answers | settings, wizard |

Kleia reuses its existing clients and adds no protocol of its own: the
transcriber of E38-2 and the embedder of E38-10 are given a provider built
from the endpoint (`ports.ToolkitSettings.Provider()`: id
`kleia_toolkit`, kind `openai`, base URL `<url>/v1`, no key, `Trusted`
copied), and the docling module of E38-8 is registered a second time as
the module `kleia_toolkit` with the endpoint's URL and no key.

**How each capability chooses it.** The choice names the endpoint kind,
as ADR 0057 allows for a service that serves no model:

- `transcription.provider: kleia_toolkit`, the model empty for the
  toolkit's (the one the stack loads; since ADR 0084, amended 2026-11-29,
  the toolkit's gateway alone picks it, and Kleia names none);
- `knowledge.embedder.provider: kleia_toolkit`, the model empty for the
  toolkit's (`ports.ToolkitEmbeddingModel`, the granite model of
  [ADR 0014](0014-local-semantic-search.md)); its dimensions come from the
  embedder's test call, as for any provider;
- the module id `kleia_toolkit` in the document routing table. "Use the
  Kleia toolkit" (E38-9) fills every type with it.

A provider of `Settings.Providers` may not take the id `kleia_toolkit`:
the settings validation refuses it, so a choice never names two things.

**No credential and no warning on loopback.** On loopback the toolkit is
this computer: no key is sent, no consent is asked. On another host it
follows ADR 0057: the content leaves the machine and the consent of the
capability is asked, unless the endpoint is marked `trusted`. The
self-hosted toolkit never takes a key: a user who exposes it beyond
loopback protects it with their own network.

**No fallback.** An unreachable toolkit returns
`settings.provider_unreachable` {id: `kleia_toolkit`}, as the three
reused clients already answer; Kleia never sends the content elsewhere.

**Long files.** The toolkit transcribes long files whole: the transcriber
does not split audio for the `kleia_toolkit` provider, whatever
`transcription.max_upload_mib` says.

**The hosted toolkit comes later, with the same APIs.** A hosted, paid
toolkit (E38-22) serves the same routes, is reached with the Kleia account
credential and metered by the gateway (E33, E34). It is the same endpoint
kind with a hosted URL, not a new protocol; its consent says the content
leaves the machine.

**Supersedes in part 0057.** From [ADR 0057](0057-provider-choice-per-capability.md):

- "The toolkit authenticates with the Kleia account credential (E33,
  E34), never with a key of its own in the settings" is superseded: the
  self-hosted toolkit needs no credential; only the hosted one (E38-22)
  uses the account credential;
- the toolkit reached through the entry of kind `kleia` of
  `Settings.Providers` (#379) is superseded: it is the `kleia_toolkit`
  endpoint. The entry of kind `kleia` stays the Kleia LLM provider of
  #379, offered by the wizard from E38-23.

The rest of 0057 stands: the four capabilities, the explicit choice, the
consent, no silent fallback, the traceability, the routing table.

## Consequences

- The toolkit tickets (E38-5, E38-13, E38-14, E38-21) and the setup
  wizard (E38-15) no longer wait for the account or the gateway; the
  embedded runtimes can be removed (E38-16 to E38-18) once they land.
- Running the default offer needs Docker and a few gigabytes of images
  and models on the user's machine, which the user installs, not Kleia.
- One endpoint serves three capabilities: changing its URL moves them all
  at once; each capability still has its own choice and consent.
- The journal records `provider: kleia_toolkit` (`module: kleia_toolkit`
  for documents) like any other provider.

## Alternatives rejected

- **Keep the toolkit behind the account**: the three capabilities would
  wait for E33 and E34, and the embedded runtimes could not be removed.
- **A `Settings.Providers` entry per toolkit service**: three entries to
  keep in step, two of which (docling-serve, the health route) serve no
  model; one endpoint is what the user runs.
- **A Kleia protocol in front of the services**: a fourth client to write
  and test, for APIs Kleia already speaks.
- **An API key for the self-hosted toolkit**: on loopback it protects
  nothing a local process could not already read; off loopback the user's
  network is the place to protect it.
