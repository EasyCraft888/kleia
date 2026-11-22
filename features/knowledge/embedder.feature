# language: en
@E16-1
Feature: Embedder port
  The embedder turns texts into vectors whose distance reflects their
  meaning. It names its model and the size of its vectors, and embeds a
  batch of texts for a purpose: a document stored in the index, or a search
  query. The rest of the epic is built on this contract; its scenarios use
  the deterministic fake embedder of the tests, a bag of hashed words.

  Background:
    Given an embedder for the model "fake-embedder" with 64 dimensions

  Scenario: the embedder names its model and gives one vector per text, in order
    When the embedder embeds these documents:
      | Quarterly budget review |
      | Holiday photos          |
      | Team offsite agenda     |
    Then it returns 3 vectors of 64 values
    And vector 1 is the vector of "Quarterly budget review"
    And vector 3 is the vector of "Team offsite agenda"
    And the embedder names the model "fake-embedder" with 64 dimensions

  Scenario: the same text always gives the same vector, whatever its case and accents
    When the embedder embeds the query "Comité de BUDGET" twice
    Then both vectors are identical
    And the vector of "comite de budget" is identical to them

  Scenario: a query is closer to the document that shares its meaning
    When the embedder embeds these documents:
      | Quarterly budget review |
      | Holiday photos          |
    And the embedder embeds the query "budget for the quarter"
    Then the query is closer to "Quarterly budget review" than to "Holiday photos"

  Scenario: the purpose of each batch reaches the embedder
    When the embedder embeds these documents:
      | Quarterly budget review |
    And the embedder embeds the query "budget"
    Then the embedder received a "document" batch of 1 text, then a "query" batch of 1 text

  Scenario: an empty batch returns no vector and no error
    When the embedder embeds no document
    Then it returns 0 vectors

  Scenario: a failing embedder reports the embedding as unavailable
    Given the embedder cannot answer
    When the embedder embeds the query "budget"
    Then the embedding fails as unavailable
