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

  Scenario: a provider's embedder is saved, and none is chosen by default
    Then the configuration file chooses no embedder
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

    @E47-11
    Examples:
      | choice                              | code                       |
      | a Qdrant server as the vector store | settings.unknown_provider  |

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
    And the configuration file chooses no embedder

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
    And the application log records 1 provider choice change of "embedding" from "none" to "openai"

  @E38-10
  Scenario: saving the same remote embedder again keeps the first consent and logs nothing new
    Given the application log is captured
    And the clock reads "2026-11-26T09:00:00Z"
    And the user chose the model "text-embedding-3-small" of "openai", with 1536 dimensions
    And the clock reads "2026-11-27T10:00:00Z"
    When the user chooses the model "text-embedding-3-small" of "openai", with 1536 dimensions
    Then the configuration file records the consent to the embedder on "2026-11-26T09:00:00Z"
    And the application log records 1 provider choice change of "embedding" from "none" to "openai"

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
