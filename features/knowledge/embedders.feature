# language: en
@E16-5
Feature: Local and provider embedders
  Two embedders share one client of the OpenAI-compatible /v1/embeddings
  endpoint. The local embedder is the default and needs no configuration:
  it downloads its model on first use, starts the embedded llama-server on
  demand and adds the model's prompts. The provider embedder uses a
  provider of the settings, whose key comes from the keychain. Failures
  reach the interface as error codes.

  The scenarios run the fake llama-server, a local model server and a local
  OpenAI-compatible server; real responses of llama-server and of Ollama
  (nomic-embed-text, through the provider embedder) are replayed from
  testdata/.

  Scenario: with no configuration, the local embedder downloads its model, starts the server and embeds
    Given no embedder is configured
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the embedder used is the local one, with the model "test-model" of 64 dimensions
    And the model was downloaded into the models folder
    And the local server runs with that model
    And 2 vectors of 64 values come back

  Scenario: the local embedder adds the model's prompts
    Given no embedder is configured
    And the local model expects "query: " before a query and "passage: " before a document
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    And Kleia embeds the query "budget"
    Then the local server received the texts:
      | passage: Quarterly budget |
      | passage: Holiday photos   |
      | query: budget             |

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

  Scenario: a build without the local runtime reports it with a code
    Given no embedder is configured
    And the build embeds no llama-server runtime for the local embedder
    When Kleia embeds the documents "Quarterly budget" and "Holiday photos"
    Then the embedding fails with the code "knowledge.runtime_missing"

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
