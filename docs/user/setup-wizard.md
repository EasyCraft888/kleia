# Setup wizard

At startup, when Kleia has no model to talk with, or nobody to transcribe
your recordings, read your documents or compute the embeddings of the
semantic search, the setup wizard opens in the centre of the window. It
has two steps; every choice it saves is the same as in the
[settings](configuration.md#the-settings-screen), and you can change it
there later.

## Step 1: your conversation model

The cards of the providers, as in **Settings › Providers and models**: save
the API key of your provider (Anthropic, OpenAI, OpenRouter), or the
address of a model running on this computer (LM Studio, Ollama), then tick
the models to offer. The key goes to the system keychain, never to the
configuration file.

Each card has a **Test** button, which lists the models of the provider (see
[Connection test](configuration.md#connection-test-and-key-removal)); a card
with no result is tested when it opens. **Next** is offered once the
provider of your default model passed its test.

**Set up later** closes the wizard without saving anything else, whether a
test passed or not.

## Step 2: transcription, documents and semantic search

The wizard first checks whether the [Kleia toolkit](toolkit.md) answers at
its address:

- **it answers**: it is chosen for transcription, documents and semantic
  search;
- **it does not answer**: nothing is chosen, and **Read “Self-hosted
  toolkit”** opens the page that explains how to install it, in the side
  panel. Once it runs, **Check again**.

For each of the three capabilities you can keep the toolkit, choose
another provider you already configured (with its model, for transcription
and semantic search), or **Skip: not configured**. A capability you skip
stays off until you choose a provider for it in the settings: attaching a
recording or searching by meaning then says that it is not configured.

The step also offers the **Light model** of the small extras (see
[Light model](configuration.md#light-model)): when the toolkit serves one and
you keep the toolkit for another capability, the light model follows it and
nothing more is saved; otherwise choose a provider and its model, or skip it.

The semantic index itself stays on this computer; you can move it to the
Kleia toolkit in **Settings › Semantic search**.

**Finish** saves your choices. When one of them sends content to another
computer (an online provider, a toolkit on another machine), a dialog first
lists what leaves this computer, with the same words as the settings;
**Send and finish** gives your consent, **Cancel** saves nothing. A toolkit
on this computer asks for no consent.

## Opening it again

Once you finished it or chose to set it up later, the wizard no longer opens on its own,
even if a capability is still not configured. To open it again: **Settings
› General › Open the setup wizard**.

Kleia records the date you went through it in the configuration file:

```yaml
setup:
  completed_at: "2026-11-26T09:00:00Z"
```

Removing these lines opens the wizard again at the next start, if something
is still not configured.
