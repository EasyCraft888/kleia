# language: en
@E38-20 @E45-7 @network
Feature: The Kleia toolkit stack answers Kleia's clients
  The Kleia toolkit (ADR 0065, 0084) is the stack of compose.yaml: one
  gateway answering Kleia over gRPC at KLEIA_TOOLKIT_URL
  (http://127.0.0.1:8765 when unset), with the key KLEIA_TOOLKIT_API_KEY
  when the gateway requires one. Every scenario goes through the desktop's
  gateway client (toolkitgrpc), the key in an in-memory keychain bound to
  the toolkit's address, as the settings save it.

  They need the whole stack, the semantic index included: nothing is
  skipped, a capability the gateway does not serve fails its scenario.
  What they send is made by the test (a word, a one-page PDF, a
  one-chapter EPUB, a tone sent through an upload and a transcription
  job); the index scenario writes under an installation id of its own and
  forgets what it wrote.

  On this computer:
    PROFILES=qdrant task toolkit:up
    go test ./internal/acceptance/ -godog.tags='@E45-7 && @network'
  On a server (compose.yaml + compose.dokploy.yaml):
    KLEIA_TOOLKIT_URL=https://toolkit.example.com KLEIA_TOOLKIT_API_KEY=<key> \
      go test ./internal/acceptance/ -godog.tags='@E45-7 && @network'

  Background:
    Given the Kleia toolkit stack running at KLEIA_TOOLKIT_URL, with the key KLEIA_TOOLKIT_API_KEY

  @E45-1
  Scenario: the gateway answers its health check when the stack is up
    When the gateway's grpc.health.v1 is asked
    Then it answers SERVING

  Scenario: the gateway says what it serves, and is recent enough for this Kleia
    When the gateway's Toolkit.Info is asked
    Then it serves embedding, document_analysis, transcription and vector_store
    And its API revision is the one this Kleia needs, or later

  @E45-2
  Scenario: the gateway accepts the key Kleia sends
    When Kleia checks its key with the gateway
    Then the gateway accepts it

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

  @E45-3
  Scenario: the gateway's book conversion reads an EPUB's chapter
    When Kleia's document module reads on the toolkit an EPUB whose chapter "Smoke" says "Kleia toolkit book test"
    Then the text it returns contains "Kleia toolkit book test"

  @E45-5
  Scenario: the toolkit's index finds what Kleia indexed, then forgets it
    Given the Kleia toolkit store, under an installation id of the scenario's own
    When Kleia indexes a note saying "The heron nests by the old mill" with the toolkit's embeddings
    And Kleia searches the toolkit store for "Where does the heron nest?"
    Then the note is the first hit
    When Kleia forgets the note
    Then the toolkit store no longer lists it
