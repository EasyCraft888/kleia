# Sandboxed local model

A sandboxed local model is a model that Kleia runs itself, in a process
that cannot open a connection of its own. It is a different thing from
LM Studio or Ollama, which you run yourself.

## What you need

Two files you already have on your computer:

- a **program** that serves a model, for example `llama-server` from
  llama.cpp;
- a **model file** in the GGUF format.

Kleia downloads and embeds neither of them. It does not choose a model for
you.

## Set it up

In **Settings › Providers and models**, open the **Sandboxed local model**
card, fill in **Program** and **Model file (GGUF)** with the paths of the two
files, then click **Save the model**. There is no address and no API key to
give.

Kleia checks both paths when you save. A refusal is explained on the card
and nothing is saved: a missing file, or a model file inside a folder that
Kleia keeps for itself. The model appears in the model selector, under the
name of its file, only once both paths pass the same checks.

## What the sandbox guarantees

While it runs, the process **cannot open a connection of its own**, to the
internet or to your network. Kleia talks to it through a private channel on
your computer, starts it when a conversation first uses it and stops it when
the last conversation using it leaves, or when Kleia quits.

This is available on **macOS only** for now. On any other system Kleia
refuses to start the model and starts nothing.

In the header, the model carries **Sandboxed · no connection of its own**.
That is all the marker says. It does not change your permissions.

## What the sandbox does not do

- A tool you allowed can still send data. If the conversation may send
  emails or search the web, an email or a search can still leave your
  computer, whatever model is used. See [Validation](validation.md).
- Moving the conversation to a remote model sends its history to that
  provider. Kleia asks you once before doing it.

## Speed

The model runs on the processor only, so it can be slower than LM Studio,
Ollama or a remote model, especially with a large model file.

## How it differs from the others

- **LM Studio and Ollama** run outside Kleia: Kleia does not start them and
  does not confine them. Their cards and their group in the model selector
  say **Not sandboxed**.
- **[Incognito mode](incognito.md)** stops Kleia from recording a
  conversation. It does not confine a process that sends data out, and the
  sandbox does not stop the recording.
