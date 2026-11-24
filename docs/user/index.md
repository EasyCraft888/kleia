# Welcome to Kleia

Kleia is an executive assistant that works on your computer: it takes notes,
keeps your task lists, reads and prepares your emails, organises your files
and searches the web.

## How Kleia acts

Kleia relies on an AI model (Claude, OpenAI, a model through OpenRouter, or a
local model with LM Studio or Ollama). The model only **proposes** actions:
it is the application, on your machine, that runs them.

- Your files leave your computer only if their content is sent to the model
  to answer your request.
- With a local model, nothing leaves your machine.

## You stay in control

Every action goes through the validation policy that **you** set: some run on
their own, others wait for your approval, others are forbidden. See
[Validating actions](validation.md).

When a conversation contains content that came from outside (an email, a web
page), Kleia takes extra care. See [External content](external-content.md).

## Getting started

1. Choose a model provider and save its key:
   [Configuration](configuration.md#model-providers).
2. Write your request in the conversation, as you would to an assistant.

Not sure how to do something in Kleia? Ask the assistant: it reads this guide
to answer you and tells you which page it used.
