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
