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

  @E24-3
  Scenario: the chunks indexed with one folder keep it, their sender lowercased and its domain filled in
    Given a knowledge.db written before the multi-valued folders, for the model "fake-embedder" with 64 dimensions, holding the email "msg-1" of the account "work" in the folder "INBOX" from "Boss@Corp.example", with the chunk "Budget approval for the finance team"
    When the knowledge index is opened on it
    And the index is searched for "Budget approval", 3 results at most, in the emails in the folder "INBOX"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
    When the index is searched for "Budget approval", 3 results at most, in the emails from the domain "corp.example"
    Then the results come from:
      | kind  | source |
      | email | msg-1  |
    And the first result has the account "work", the folder "INBOX", the sender "boss@corp.example" and the date "2026-03-01"
