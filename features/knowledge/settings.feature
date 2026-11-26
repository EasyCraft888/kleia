# language: en
@E16-8
Feature: Semantic search settings service
  The "Semantic search" section of the interface talks to the knowledge
  service: it saves the sources and the embedder in the configuration file,
  starts an indexing pass after every change, and refuses with error codes,
  never with text.

  Background:
    Given the settings declare the providers "openai" (remote) and "lmstudio" (local)

  Scenario: added and removed sources are saved and start a pass
    When the user adds the folder "Notes" and the file "plan.md" to the sources
    Then the configuration file lists the sources "Notes" and "plan.md"
    And an indexing pass was asked 1 time
    When the user removes the source "Notes" in the settings
    Then the configuration file lists the sources "plan.md"
    And an indexing pass was asked 2 times

  Scenario: the section offers the OpenAI-compatible providers and says which are remote
    Then the section offers the provider "openai" as remote and "lmstudio" as local

  Scenario: a provider's embedder is saved, and the local one is the default
    Then the configuration file chooses the local embedder
    When the user chooses the model "text-embedding-3-small" of "openai", with 1536 dimensions
    Then the configuration file chooses the model "text-embedding-3-small" of "openai", with 1536 dimensions

  Scenario Outline: a wrong choice is refused with the code <code>
    When the user makes the wrong choice <choice>
    Then the change is refused with the code "<code>"
    And no indexing pass was asked

    Examples:
      | choice                              | code                       |
      | a relative source path              | knowledge.invalid_source   |
      | a provider model without dimensions | knowledge.invalid_embedder |
      | an unknown provider                 | settings.unknown_provider  |

    @E38-12
    Examples:
      | choice                              | code                       |
      | a Qdrant store at an ftp address    | settings.invalid_url       |

  # E38-10: the embedder choice is a provider choice per capability (ADR
  # 0057). "Test" sends one probe text to the provider of the form and
  # reports the size of the vectors; it saves nothing. Saving a remote
  # provider stores the user's consent with the date of the injected clock,
  # and a change of provider writes one line to the application log. The
  # probe is the test's: it answers what each scenario tells it.

  @E38-10
  Scenario: testing an OpenAI embedder reports 1536 dimensions
    Given the provider "openai" answers the probe with vectors of 1536 values
    When the user tests the model "text-embedding-3-small" of "openai", with no size given
    Then the test reports 1536 dimensions
    And the provider "openai" was probed 1 time, for the model "text-embedding-3-small"
    And the configuration file chooses the local embedder

  @E38-10
  Scenario: a model whose vectors do not have the size given is refused
    Given the provider "openai" answers the probe with vectors of 1024 values
    When the user tests the model "text-embedding-3-small" of "openai", with 1536 dimensions
    Then the test is refused with the code "knowledge.embedder_dimensions_mismatch", expecting 1536 and getting 1024

  @E38-10
  Scenario: saving a remote embedder stores the consent, dated, and logs the switch
    Given the application log is captured
    And the clock reads "2026-11-26T09:00:00Z"
    When the user chooses the model "text-embedding-3-small" of "openai", with 1536 dimensions
    Then the configuration file records the consent to the embedder on "2026-11-26T09:00:00Z"
    And the application log records 1 provider choice change of "embedding" from "local" to "openai"

  @E38-10
  Scenario: saving the same remote embedder again keeps the first consent and logs nothing new
    Given the application log is captured
    And the clock reads "2026-11-26T09:00:00Z"
    And the user chose the model "text-embedding-3-small" of "openai", with 1536 dimensions
    And the clock reads "2026-11-27T10:00:00Z"
    When the user chooses the model "text-embedding-3-small" of "openai", with 1536 dimensions
    Then the configuration file records the consent to the embedder on "2026-11-26T09:00:00Z"
    And the application log records 1 provider choice change of "embedding" from "local" to "openai"

  # E38-3: whether the indexed content leaves the computer follows the rule
  # of every capability (ADR 0057): it does, unless the provider's address
  # is on this computer (localhost, 127.0.0.0/8, ::1) or the provider is
  # marked trusted. A provider marked local only costs nothing.

  @E38-3
  Scenario: the semantic search says content leaves the computer by the rule of every capability
    Given the settings also declare the provider "office" at "https://office.replay.invalid/v1", marked local
    And the settings also declare the provider "lan" at "http://192.168.1.20:8000/v1", marked trusted
    When the user opens the semantic search section
    Then the semantic search offers the providers:
      | provider | content leaves the computer |
      | openai   | yes                         |
      | lmstudio | no                          |
      | office   | yes                         |
      | lan      | no                          |

  # E38-12: the vector store is the capability vector_store (ADR 0057), the
  # endpoint kind "qdrant" or, with none, the local index. Saving a store on
  # another host stores the user's consent with the date of the injected
  # clock; a store on loopback or marked trusted needs none. Its key goes to
  # the keychain under "provider/qdrant", never to the configuration file.
  # "Test the connection" only reads the server (the fake Qdrant server of
  # the E38-11 steps) and saves nothing; saving does not test.

  @E38-12
  Scenario: choosing a Qdrant on another host stores the consent, dated, and starts a pass
    Given the application log is captured
    And the clock reads "2026-11-26T09:00:00Z"
    When the user chooses the Qdrant store "https://qdrant.example.com:6333" with the collection "notes"
    Then the configuration file chooses the Qdrant store "https://qdrant.example.com:6333" with the collection "notes"
    And the configuration file records the consent to the store on "2026-11-26T09:00:00Z"
    And the section reports the Qdrant store "https://qdrant.example.com:6333" with the collection "notes", consented on "2026-11-26T09:00:00Z"
    And an indexing pass was asked 1 time
    And the application log records 1 provider choice change of "vector_store" from "local" to "qdrant"

  @E38-12
  Scenario Outline: a Qdrant on this computer or marked trusted needs no consent
    When the user chooses the Qdrant store "<url>", <trust>
    Then the configuration file chooses the Qdrant store "<url>" with the collection "kleia"
    And the configuration file records no consent to the store

    Examples:
      | url                             | trust       |
      | http://localhost:6333           | not trusted |
      | http://127.0.0.1:6333           | not trusted |
      | http://[::1]:6333               | not trusted |
      | https://qdrant.example.com:6333 | trusted     |

  @E38-12
  Scenario Outline: the consent is kept for the same store and asked again for another
    Given the clock reads "2026-11-26T09:00:00Z"
    And the user chose the Qdrant store "https://qdrant.example.com:6333" with the collection "notes"
    And the clock reads "2026-11-27T10:00:00Z"
    When the user chooses the Qdrant store "<url>" with the collection "<collection>"
    Then the configuration file records the consent to the store on "<consented>"

    Examples:
      | url                             | collection | consented            |
      | https://qdrant.example.com:6333 | notes      | 2026-11-26T09:00:00Z |
      | https://qdrant.example.com:6333 | archive    | 2026-11-27T10:00:00Z |
      | https://vectors.example.org     | notes      | 2026-11-27T10:00:00Z |

  @E38-12
  Scenario: the Qdrant key goes to the keychain, never to the configuration file
    Given the user chose the Qdrant store "https://qdrant.example.com:6333" with the collection "notes"
    When the user saves the Qdrant key "qd-secret-4711"
    Then the Qdrant key in the keychain under "provider/qdrant" is "qd-secret-4711"
    And the key "qd-secret-4711" is nowhere in the configuration file

  @E38-12
  Scenario Outline: testing the connection only reads the server and reports <result>
    Given a Qdrant server that accepts the key "first-key"
    And the user saved the Qdrant key "first-key"
    And <server>
    When the user tests the connection to that Qdrant server with the collection "kleia"
    Then the connection test reports "<result>"
    And the connection test wrote nothing to the Qdrant server
    And the configuration file chooses the local store

    Examples:
      | server                                                       | result                             |
      | the Qdrant server holds no collection "kleia"                | ok                                 |
      | the Qdrant server holds the collection "kleia" of Kleia      | ok                                 |
      | the Qdrant server holds a collection "kleia" of another tool | knowledge.store_foreign_collection |
      | the Qdrant server no longer accepts the key in the keychain  | knowledge.store_unauthorized       |
      | the Qdrant server reports the version "1.9.0"                | knowledge.store_rejected           |
      | the Qdrant server is stopped                                 | knowledge.store_unreachable        |
