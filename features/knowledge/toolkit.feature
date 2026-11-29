# language: en
@E38-14
Feature: Embeddings through the Kleia toolkit
  The embedding capability chooses the Kleia toolkit by naming the provider
  "kleia_toolkit" (ADR 0065). Kleia then reaches the toolkit's gateway over
  gRPC (ADR 0084): Embeddings.Embed for the texts, under the toolkit URL of
  the settings, with the toolkit's model when the choice names none, and
  never with a credential. The "Test" of the embedder asks the gateway its
  model (Embeddings.Model): the gateway measures it once by embedding a
  fixed probe text, never the user's. Before its first call on a
  connection, Kleia asks the gateway its API revision (Toolkit.Info, E45-6). The gateway serves one model: a
  choice naming another is settings.provider_unsupported, and so is a
  gateway with no embeddings upstream.

  On this computer the toolkit needs no consent; on another host the
  indexed content leaves the machine and the embedder's consent is
  recorded, unless the toolkit is marked trusted. An unreachable toolkit
  fails with the embedder's code and writes one line to the application
  log: the content is never sent to another provider.

  The scenarios drive the semantic search settings service, the indexer
  and the knowledge.search tool as the composition root wires them, on a
  fake toolkit: the real gateway on an in-memory gRPC listener, whose
  embeddings upstream is a fake OpenAI-compatible /v1/embeddings server on
  loopback. The provider "openai" of the Background is a fake server too,
  so that a fallback would be seen.

  Background:
    Given the settings declare the providers "openai" (remote) and "lmstudio" (local)
    And a fake Kleia toolkit on this computer serves vectors of 8 values

  @E45-1
  Scenario: testing the toolkit embedder asks the gateway its model
    When the user tests the toolkit embedder, with no model and no size given
    Then the test reports 8 dimensions
    And the gateway received 1 call of "kleia.toolkit.v1.Embeddings/Model" after its "kleia.toolkit.v1.Toolkit/Info", and no other, without credential
    And the embeddings upstream embedded only the probe text "kleia", for the model "granite-embedding-311m-multilingual-r2"
    And the configuration file chooses no embedder

  @E45-1
  Scenario: the files are indexed and searched through the toolkit, without credential
    Given the user chose the toolkit embedder, with no model, with 8 dimensions
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And the source "Notes" holds the file "lyon.md" reading "Trip to Lyon in March"
    When Kleia indexes the sources through the configured embedder
    And the model searches the knowledge for "budget review" through the configured embedder
    Then the index holds 2 passages of the model "kleia_toolkit/granite-embedding-311m-multilingual-r2"
    And the search finds "budget.md" first, by meaning
    And the gateway received only "kleia.toolkit.v1.Embeddings/Embed" calls after its "kleia.toolkit.v1.Toolkit/Info", without credential
    And every request the embeddings upstream received was for the model "granite-embedding-311m-multilingual-r2"
    And nothing was embedded by another provider

  Scenario: the toolkit on this computer needs no consent
    Given the clock reads "2026-11-26T09:00:00Z"
    When the user chooses the toolkit embedder, with no model, with 8 dimensions
    Then the configuration file chooses the toolkit embedder, with no model, with 8 dimensions
    And the configuration file records no consent to the embedder
    And the toolkit received no embedding request

  Scenario Outline: the toolkit at "<url>", <trust>, <needs> the consent
    Given the clock reads "2026-11-26T09:00:00Z"
    And the toolkit is at "<url>", <trust>
    When the user chooses the toolkit embedder, with no model, with 8 dimensions
    Then the configuration file records <consent>

    Examples:
      | url                         | trust       | needs         | consent                                               |
      | https://toolkit.example.com | not trusted | needs         | the consent to the embedder on "2026-11-26T09:00:00Z" |
      | http://192.168.1.20:8765    | not trusted | needs         | the consent to the embedder on "2026-11-26T09:00:00Z" |
      | https://toolkit.example.com | trusted     | does not need | no consent to the embedder                            |
      | http://localhost:8765       | not trusted | does not need | no consent to the embedder                            |

  Scenario: an unreachable toolkit fails the pass with its code, and nothing is embedded elsewhere
    Given the application log is captured
    And the user chose the toolkit embedder, with no model, with 8 dimensions
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And the fake Kleia toolkit is stopped
    When Kleia indexes the sources through the configured embedder
    Then the indexing pass fails with the code "knowledge.embedder_unavailable"
    And the application log records 1 failure of the "embedding" provider "kleia_toolkit" with the code "knowledge.embedder_unavailable"
    And nothing was embedded by another provider

  Scenario: testing an unreachable toolkit is refused with its code
    Given the application log is captured
    And the fake Kleia toolkit is stopped
    When the user tests the toolkit embedder, with no model and no size given
    Then the test fails with the code "knowledge.embedder_unavailable"
    And the application log records 1 failure of the "embedding" provider "kleia_toolkit" with the code "knowledge.embedder_unavailable"
    And nothing was embedded by another provider

  Scenario: a new toolkit URL moves the embedder to the new address
    Given the user chose the toolkit embedder, with no model, with 8 dimensions
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    When the toolkit URL of the settings moves to a second fake toolkit on this computer
    And Kleia indexes the sources through the configured embedder
    Then the index holds 1 passage of the model "kleia_toolkit/granite-embedding-311m-multilingual-r2"
    And the second toolkit received the embedding requests, and the first none

  @E45-1
  Scenario: a gateway with no embeddings upstream does not offer the capability
    Given the fake Kleia toolkit has no embeddings upstream
    When the user tests the toolkit embedder, with no model and no size given
    Then the test fails with the code "settings.provider_unsupported"

  @E45-1
  Scenario: a choice naming a model the gateway does not serve is refused, and nothing is embedded
    Given the user chose the toolkit embedder, with the model "another-embedding-model", with 8 dimensions
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    When Kleia indexes the sources through the configured embedder
    Then the indexing pass fails with the code "settings.provider_unsupported"
    And the embeddings upstream received no request
    And nothing was embedded by another provider
