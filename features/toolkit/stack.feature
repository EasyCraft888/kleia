# language: en
@E38-20 @network
Feature: The self-hosted Kleia toolkit stack answers Kleia's clients
  The Kleia toolkit (ADR 0065) is the Docker Compose stack of compose.yaml,
  run by the user: one base URL, http://127.0.0.1:8765 unless
  KLEIA_TOOLKIT_URL names another, serving the OpenAI transcription and
  embeddings APIs, the docling-serve conversion and a health route.

  These smoke scenarios need the stack running (task toolkit:up) and are
  run with -godog.tags=@E38-20. They call each route with the client Kleia
  uses for it, given the toolkit as its provider (ports.ToolkitSettings):
  the transcriber of E38-2, the embedder of E38-10, the docling module of
  E38-8. What they send is made by the test: a tone, a word, a one-page PDF.

  Background:
    Given the Kleia toolkit stack running at KLEIA_TOOLKIT_URL

  Scenario: the health route answers when the stack is up
    When the toolkit's health route is asked
    Then it answers 200

  Scenario: the embeddings route returns a vector of the granite model
    When Kleia's embedder asks the toolkit for the vector of "Kleia" with the toolkit's model
    Then a vector of 768 dimensions comes back

  Scenario: the transcription route transcribes a short recording whole
    When Kleia's transcriber sends the toolkit a 2-second WAV recording with the toolkit's model
    Then the toolkit answers a transcript of about 2 seconds, from the provider "kleia_toolkit"

  Scenario: the conversion route turns a PDF into Markdown
    When the docling module reads on the toolkit a one-page PDF saying "Kleia toolkit smoke test"
    Then the text it returns contains "Kleia toolkit smoke test"
