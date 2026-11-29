# language: en
@E38-17
Feature: No embedded embedder
  Kleia no longer ships llama-server nor downloads an embedding model
  (ADR 0057, ADR 0065). The semantic search uses the embedder the user
  chose, and only that one: with none chosen, an indexing pass and the
  knowledge.search tool answer "embedding.not_configured", and the
  interface points to Settings › Semantic search.

  An index built by the embedded embedder of an earlier Kleia records its
  model; its vectors are never compared with those of another model: the
  first pass with the embedder the user then chooses rebuilds it. A
  configuration file of an earlier Kleia that still holds the idle delay of
  the embedded engine (knowledge.idle_seconds) loads; the delay is ignored
  and not written back.

  The scenarios drive the semantic search settings service, the indexer
  and the knowledge.search tool as the composition root wires them, on a
  real SQLite index and a fake Kleia toolkit: the real gateway on an
  in-memory gRPC listener over a fake embeddings upstream (ADR 0084).

  Background:
    Given the settings declare the providers "openai" (remote) and "lmstudio" (local)
    And a fake Kleia toolkit on this computer serves vectors of 8 values

  Scenario: with no embedder chosen, an indexing pass is not configured
    Given the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    When Kleia indexes the sources through the configured embedder
    Then the indexing pass fails with the code "embedding.not_configured"
    And the toolkit received no embedding request
    And nothing was embedded by another provider

  Scenario: with no embedder chosen, knowledge.search is not configured, even on an earlier index
    Given the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And an earlier Kleia indexed the sources with its embedded model "granite-embedding-311m-multilingual-r2-q8_0" of 768 values
    When the model searches the knowledge for "budget review" through the configured embedder
    Then the search through the configured embedder fails with the code "embedding.not_configured"
    And the toolkit received no embedding request

  Scenario: an index built by the embedded embedder is rebuilt once an embedder is chosen
    Given the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And an earlier Kleia indexed the sources with its embedded model "granite-embedding-311m-multilingual-r2-q8_0" of 768 values
    And the index holds 1 passage of the model "granite-embedding-311m-multilingual-r2-q8_0"
    When the user chooses the toolkit embedder, with no model, with 8 dimensions
    And Kleia indexes the sources through the configured embedder
    Then the index holds 1 passage of the model "kleia_toolkit/granite-embedding-311m-multilingual-r2"
    And the toolkit received 1 embedding request, without credential, for the model "granite-embedding-311m-multilingual-r2"
    When the model searches the knowledge for "budget review" through the configured embedder
    Then the search finds "budget.md" first, by meaning

  Scenario: a configuration file with the idle delay of the embedded engine loads, and loses it
    Given the configuration file of an earlier Kleia holds "knowledge.idle_seconds: 90"
    When Kleia loads the configuration file
    Then the configuration file loads without a problem, with no embedder chosen
    When the user chooses the toolkit embedder, with no model, with 8 dimensions
    Then the configuration file chooses the toolkit embedder, with no model, with 8 dimensions
    And the saved semantic search configuration no longer holds "idle_seconds"
