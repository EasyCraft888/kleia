# language: en
@E38-20 @network
Feature: The self-hosted Kleia toolkit stack answers Kleia's clients
  The Kleia toolkit (ADR 0065) is the Docker Compose stack of compose.yaml,
  run by the user: one base URL, http://127.0.0.1:8765 unless
  KLEIA_TOOLKIT_URL names another, where its gateway answers over gRPC
  (ADR 0084): grpc.health.v1 and kleia.toolkit.v1.

  These smoke scenarios need the stack running (task toolkit:up) and are
  run with -godog.tags=@E38-20. They go through the desktop's gateway
  client, given the toolkit's settings (ports.ToolkitSettings). What they
  send is made by the test: a tone, a word, a one-page PDF. The recording
  goes through an upload and a transcription job (E45-4).

  Background:
    Given the Kleia toolkit stack running at KLEIA_TOOLKIT_URL

  @E45-1
  Scenario: the gateway answers its health check when the stack is up
    When the gateway's grpc.health.v1 is asked
    Then it answers SERVING

  @E45-1
  Scenario: the gateway's embeddings return a vector of the granite model
    When Kleia's embedder asks the toolkit for the vector of "Kleia" with the toolkit's model
    Then a vector of 768 dimensions comes back

  @E45-4
  Scenario: the gateway's transcription transcribes a short recording whole
    When Kleia's transcriber sends the toolkit a 2-second WAV recording with the toolkit's model
    Then the toolkit answers a transcript of about 2 seconds, from the provider "kleia_toolkit"

  @E45-3
  Scenario: the gateway's document conversion turns a PDF into Markdown
    When Kleia's document module reads on the toolkit a one-page PDF saying "Kleia toolkit smoke test"
    Then the text it returns contains "Kleia toolkit smoke test"
