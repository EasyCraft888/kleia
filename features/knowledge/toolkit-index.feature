# language: en
@E45-5
Feature: The semantic index through the Kleia toolkit
  The semantic index may live with the Kleia toolkit: the store
  "kleia_toolkit" of Settings › Semantic search, which has no address,
  collection or key of its own. Kleia then calls the toolkit gateway's
  Index service over gRPC (ADR 0084 § Index), at the toolkit's address,
  with the toolkit's key, if any, and this installation's id in the
  metadata "kleia-installation". The
  gateway derives the Qdrant collection from the caller's identity and that
  id, and serves the calls through the Qdrant adapter over gRPC (ADR 0083),
  which computes the BM25 vectors. One index per computer: no message names
  a collection, and one computer's content is never found from another.

  The installation id is a random UUID kept in the data folder
  (installation-id), never in the settings.

  A gateway with no Qdrant upstream hosts no index:
  knowledge.store_not_hosted, never a fallback to the local index. When the
  indexed content would leave the computer for the toolkit, its index is
  used only with the user's consent, recorded when the store is chosen and
  withdrawn when the toolkit moves.

  The scenarios drive the semantic search settings service, the indexer
  and the knowledge.search tool as the composition root wires them, on a
  fake toolkit: the real gateway on an in-memory gRPC listener, its
  embeddings upstream a fake OpenAI-compatible server, its Qdrant upstream
  the fake Qdrant gRPC server of E44-1.

  Background:
    Given the settings declare the providers "openai" (remote) and "lmstudio" (local)
    And a fake Kleia toolkit on this computer serves vectors of 8 values
    And the fake Kleia toolkit hosts an index on a fake Qdrant server
    And the user chose the toolkit embedder, with no model, with 8 dimensions

  Scenario: a folder is indexed and searched through the toolkit's index
    Given the user chose the Kleia toolkit as the semantic index
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And the source "Notes" holds the file "lyon.md" reading "Trip to Lyon in March"
    When Kleia indexes the sources into the toolkit's index
    And the model searches the knowledge for "budget review" in the toolkit's index
    Then the search of the toolkit's index finds "budget.md" first, by meaning
    And the toolkit's index holds 2 passages of the model "kleia_toolkit/granite-embedding-311m-multilingual-r2"
    And the configuration file chooses the Kleia toolkit as the semantic index, with no address, collection or key
    And every Index call the gateway received carried this computer's installation id, without credential
    And the fake Qdrant server holds 1 collection, named after this computer's installation id
    And every passage the fake Qdrant server holds has a dense vector of 8 values and a BM25 vector

  Scenario: two computers index the same file, and neither finds the other's passages
    Given the user chose the Kleia toolkit as the semantic index
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And Kleia indexed the sources into the toolkit's index
    When the file "budget.md" of the source "Notes" now reads "Holiday photos from Lyon"
    And another computer indexes the same sources into the toolkit's index
    Then the fake Qdrant server holds 2 collections, one per computer
    And a search of this computer for "Holiday photos" finds no passage reading "Holiday photos from Lyon"
    And a search of the other computer for "Quarterly budget" finds no passage reading "Quarterly budget review"

  Scenario: the installation id survives a restart
    Given the user chose the Kleia toolkit as the semantic index
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And Kleia indexed the sources into the toolkit's index
    When Kleia starts again on the same data folder
    And the model searches the knowledge for "budget review" in the toolkit's index
    Then the search of the toolkit's index finds "budget.md" first, by meaning
    And the data folder holds the same installation id as before
    And the fake Qdrant server holds 1 collection, named after this computer's installation id

  Scenario: the index made before the toolkit had a key is still found after
    Given the user chose the Kleia toolkit as the semantic index
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And Kleia indexed the sources into the toolkit's index
    When the toolkit's gateway now requires the key "kt-0123456789abcdef0123456789abcdef", saved for its address
    And the model searches the knowledge for "budget review" in the toolkit's index
    Then the search of the toolkit's index finds "budget.md" first, by meaning
    And every Index call the gateway received since carried this computer's installation id, with the key "kt-0123456789abcdef0123456789abcdef"
    And the fake Qdrant server holds 1 collection, named after this computer's installation id

  Scenario: testing the toolkit's index runs the gateway's read-only check
    When the user tests the Kleia toolkit as the semantic index
    Then the index test succeeds
    And the gateway received 1 call of "kleia.toolkit.v1.Index/Check", and no other Index call
    And the fake Qdrant server was only read

  @E47-11
  Scenario Outline: testing the toolkit's index reports what its Qdrant server answers: <result>
    Given <server>
    When the user tests the Kleia toolkit as the semantic index
    Then the index test fails with the code "<result>"
    And the index test wrote nothing to the fake Qdrant server

    Examples:
      | server                                                                                                | result                             |
      | the toolkit's Qdrant server holds a collection of another tool under the name of this computer's index | knowledge.store_foreign_collection |
      | the toolkit's Qdrant server reports the version "1.9.0"                                               | knowledge.store_rejected           |
      | the toolkit's Qdrant server now requires a key the gateway does not hold                              | knowledge.store_unauthorized       |
      | the toolkit's Qdrant server is stopped                                                                | knowledge.store_unreachable        |

  Scenario: a gateway with no index answers knowledge.store_not_hosted, on the test and on the pass
    Given the fake Kleia toolkit hosts no index
    And the user chose the Kleia toolkit as the semantic index
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    When the user tests the Kleia toolkit as the semantic index
    And Kleia indexes the sources into the toolkit's index
    Then the index test fails with the code "knowledge.store_not_hosted"
    And the indexing pass of the toolkit's index fails with the code "knowledge.store_not_hosted"
    And the fake Qdrant server received no request

  Scenario Outline: an Index call with <wrong> is refused, and Qdrant is not called
    When an Index call reaches the gateway with <metadata>
    Then the Index call fails with the code "knowledge.store_rejected"
    And the fake Qdrant server received no request

    Examples:
      | wrong                       | metadata                         |
      | no installation id          | no installation id               |
      | an id that is not canonical | the installation id "NOT-A-UUID" |
      | two installation ids        | two installation ids             |

  Scenario: a new toolkit address withdraws the index's consent, recorded again with the user's
    Given the clock reads "2026-11-26T09:00:00Z"
    And the toolkit is at "https://toolkit.example.com", not trusted
    And the user chose the Kleia toolkit as the semantic index
    And the configuration file records the consent to the store on "2026-11-26T09:00:00Z"
    When the clock reads "2026-11-27T10:00:00Z"
    And the user moves the toolkit to "https://other.example.com", consenting
    Then the configuration file records the consent to the store on "2026-11-27T10:00:00Z"

  Scenario: the toolkit's index is not used without the consent, until it is given
    Given the user chose the Kleia toolkit as the semantic index
    And the configuration file records no consent to the store
    And the source "Notes" holds the file "budget.md" reading "Quarterly budget review"
    And the configuration file moves the toolkit to "192.168.1.20:8765", where the fake Kleia toolkit now answers
    And the user chooses the toolkit embedder, with no model, with 8 dimensions
    When Kleia indexes the sources into the toolkit's index
    Then the indexing pass of the toolkit's index fails with the code "knowledge.store_consent_required"
    And the gateway received no Index call
    When the user chooses the Kleia toolkit as the semantic index again
    And Kleia indexes the sources into the toolkit's index
    Then the toolkit's index holds 1 passage of the model "kleia_toolkit/granite-embedding-311m-multilingual-r2"
