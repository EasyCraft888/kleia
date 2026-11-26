# language: en
@E23-2
Feature: Migration of the knowledge index to chunk metadata
  The chunks indexed before the metadata of ADR 0064 stay in knowledge.db:
  a versioned migration adds the metadata, empty, to every chunk. Nothing
  is embedded again.

  Scenario: the chunks indexed before the metadata are kept and still found
    Given a knowledge.db written before the chunk metadata, for the model "fake-embedder" with 64 dimensions, holding the file "/docs/minutes.md" with the chunk "Minutes of the board meeting"
    When the knowledge index is opened on it
    Then the index lists the sources:
      | source           | chunks |
      | /docs/minutes.md | 1      |
    And the index reports the model "fake-embedder" with 64 dimensions
    When the index is searched for "Minutes of the board meeting", 3 results at most, in the file "/docs/minutes.md"
    Then the results come from:
      | kind | source           |
      | file | /docs/minutes.md |
