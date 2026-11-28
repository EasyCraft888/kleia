# language: en
@E16-5
Feature: Provider embedders
  The embedder is the provider the user chose (ADR 0057): a provider of
  the settings, whose key comes from the keychain, or the Kleia toolkit. A
  provider's embedder calls its OpenAI-compatible /v1/embeddings endpoint;
  the toolkit's goes through its gateway over gRPC (ADR 0084), whose
  embeddings upstream is the same client on llama-server. Kleia embeds no
  embedding runtime and downloads no model (E38-17): with no embedder
  chosen there is none, and nothing else is used instead. Failures reach
  the interface as error codes.

  The scenarios run a local OpenAI-compatible server; real responses of
  llama-server (the server of the toolkit's embeddings) and of Ollama
  (nomic-embed-text, through the provider embedder) are replayed from
  testdata/.

  @E38-17
  Scenario: with no embedder chosen, embedding is not configured
    Given no embedder is configured
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the embedding fails with the code "embedding.not_configured"

  Scenario: a provider of the settings is called with its key from the keychain
    Given the provider "openai" of the settings, whose key "sk-test" is in the keychain
    And the embedder chosen is the model "text-embedding-3-small" of "openai", with 4 dimensions
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the provider received 1 request, authorised with "sk-test", for the model "text-embedding-3-small"
    And the embedder names the model "openai/text-embedding-3-small"
    And 2 vectors of 4 values come back

  Scenario Outline: a provider failure reaches the interface as the code <code>
    Given the provider "openai" of the settings, whose key "sk-test" is in the keychain
    And the embedder chosen is the model "text-embedding-3-small" of "openai", with 4 dimensions
    And the provider answers <status>
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the embedding fails with the code "<code>"

    Examples:
      | status | code                            |
      | 401    | knowledge.embedder_unauthorized |
      | 429    | knowledge.embedder_rate_limited |
      | 503    | knowledge.embedder_unavailable  |

  Scenario: an embedder on a provider that is no longer in the settings is refused
    Given the embedder chosen is the model "text-embedding-3-small" of "gone", with 4 dimensions
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the embedding fails with the code "settings.unknown_provider"

  Scenario: a real response of llama-server is replayed
    When the recorded llama-server response to three sentences is replayed
    Then 3 vectors of 768 values come back
    And the French sentence is closer to its English translation than to an unrelated sentence

  Scenario: a real response of Ollama, a provider of the settings, is replayed
    When the recorded Ollama response to three sentences is replayed through the provider embedder
    Then 3 vectors of 768 values come back
    And the index knows them as the model "ollama/nomic-embed-text"
    And the first sentence is closer to its paraphrase than to an unrelated sentence

  Scenario: an embedding model Ollama does not have is reported as unavailable
    When the recorded Ollama response for an unknown model is replayed through the provider embedder
    Then the embedding fails with the code "knowledge.embedder_unavailable"
