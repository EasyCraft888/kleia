# language: en
@E38-11
Feature: Qdrant knowledge index
  The Kleia toolkit's gateway keeps the knowledge index of each computer on
  a Qdrant server (ADR 0084), through the Qdrant index these scenarios open
  directly; the desktop itself no longer points at a Qdrant server (ADR
  0086). The Qdrant index behaves as the local index: the scenarios of
  index.feature run a second time against it, on a fake Qdrant server
  (TestKnowledgeIndexContractOnQdrant), and against a real one in
  qdrant-contract.feature.
  It keeps one collection, "kleia" by default: one point records the model of
  its vectors, every chunk holds a dense vector and a sparse BM25 vector
  weighted by Qdrant's IDF, and a search fuses both in one query by
  Reciprocal Rank Fusion.

  The index is derived data: when the server cannot be used, the index fails
  with a code and writes nothing on the machine instead (ADR 0058).

  Background:
    Given a Qdrant server that accepts the key "first-key"
    And the keychain holds "first-key" as the Qdrant key
    And an empty knowledge index on that Qdrant server for the model "fake-embedder" with 64 dimensions
    And the file "/docs/budget.md" is indexed with the chunks:
      | Quarterly budget review for the finance team |
      | Travel expenses of the sales team            |
    And the file "/docs/holiday.md" is indexed with the chunks:
      | Holiday photos from Lyon |
      | Comité des fêtes         |

  Scenario: a search fuses the meaning and the words in one query, the words sent only as a sparse vector
    When the index is searched for "quarterly budget AND finance:* -travel (", 3 results at most
    Then the search succeeds
    And the search reached the Qdrant server in one query fusing by RRF the dense vectors and the BM25 vectors
    And no request to the Qdrant server holds the words "quarterly", "budget", "finance" or "travel"

  Scenario: every request carries the key the keychain holds when it is sent
    Given the Qdrant server now accepts only the key "second-key"
    And the keychain now holds "second-key" as the Qdrant key
    When the index is searched by keyword only for "budget"
    Then the search succeeds
    And every request of the search carried the key "second-key" in its api-key header
    And no request to the Qdrant server holds a key in its address or its body

  Scenario: a change of model recreates the collection at the new size
    When the index is set to the model "other-model" with 32 dimensions
    Then the index asks for a rebuild
    And the Qdrant collection "kleia" holds dense vectors of 32 dimensions compared by cosine and sparse vectors weighted by IDF
    And the Qdrant collection "kleia" holds only the record of the model "other-model" with 32 dimensions

  Scenario: the collection keeps the model and the sources when Kleia starts again
    When Kleia opens the index again on the same Qdrant server for the model "fake-embedder" with 64 dimensions
    Then the index does not ask for a rebuild
    And the index reports the model "fake-embedder" with 64 dimensions
    And the index lists the sources:
      | source           | chunks |
      | /docs/budget.md  | 2      |
      | /docs/holiday.md | 2      |

  Scenario Outline: a server that cannot be used fails with its code and nothing is written locally
    Given <failure>
    When the file "/docs/minutes.md" is sent to the index with the chunk "Board minutes"
    Then indexing fails with "<error>"
    And nothing is written in the data folder

    Examples:
      | failure                                                     | error                                 |
      | the Qdrant server is stopped                                | knowledge.store_unreachable           |
      | the Qdrant server answers 503 to every request              | knowledge.store_unreachable           |
      | the Qdrant server answers something other than JSON         | knowledge.store_unreachable           |
      | the Qdrant server no longer accepts the key in the keychain | knowledge.store_unauthorized          |
      | the Qdrant key in the keychain may only read                | knowledge.store_unauthorized          |
      | the keychain no longer holds the Qdrant key                 | settings.provider_key_missing id=qdrant |
