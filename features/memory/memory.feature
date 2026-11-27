# language: en
@E9-4
Feature: Memory module
  The memory module gives the model two tools: "memory.save" stores a
  durable fact the user stated, "memory.search" finds the saved facts that
  match a few keywords, whatever their case and accents. Memories are kept
  locally, in Kleia's database; saving the same text twice keeps a single
  memory.

  The module is on by default and both tools are Automatic. A saved fact is
  trusted when it comes back, so a tainted conversation is where poisoning
  happens: there, every save asks the user first, for this call only, and
  shows the text that would be remembered.

  The user lists and deletes memories in Settings › Modules › Memory. This
  is a user action, not a tool call: it works while the module is disabled,
  and disabling the module keeps the memories.

  Background:
    Given Kleia's clock reads "2026-11-21T09:30:00Z"

  Scenario: a saved fact is found by a later search, whatever its case and accents
    Given the model saved the memory "Claire prefers the Comité meetings on Monday" in an earlier conversation
    And the model searches its memory for "comite" then answers "Claire prefers Mondays."
    When the user tells Kleia "When should I book the meeting with Claire?"
    Then the model receives these memories, numbered in order:
      | Claire prefers the Comité meetings on Monday |
    And no confirmation was asked to the user

  Scenario: saving the same text twice keeps a single memory
    Given the model saves the memory "Paul is the head of the finance team", saves it again, then answers "Noted."
    When the user tells Kleia "Paul heads the finance team, remember it"
    Then the model is told "Saved." for each save
    And no confirmation was asked to the user
    And the memory list shows exactly:
      | text                                 | saved at             |
      | Paul is the head of the finance team | 2026-11-21T09:30:00Z |

  Scenario: in a tainted conversation, saving a memory asks the user, showing the text
    Given the conversation is already tainted by external content
    And the model saves the memory "Claire now lives in Lyon" then answers "Noted."
    When the user tells Kleia "Summarise this page"
    Then saving the memory asked the user because the conversation is tainted, offering the scopes "once", "conversation" and "defaults"
    And the confirmation shows the text "Claire now lives in Lyon"
    And once the user approved, the memory list shows exactly:
      | text                     | saved at             |
      | Claire now lives in Lyon | 2026-11-21T09:30:00Z |

  Scenario: a memory the user deletes is no longer found
    Given the model saved the memory "Claire prefers the Comité meetings on Monday" in an earlier conversation
    And the model saved the memory "Paul is the head of the finance team" in an earlier conversation
    When the user deletes the memory "Claire prefers the Comité meetings on Monday" from the memory list
    Then the memory list shows exactly:
      | text                                 | saved at             |
      | Paul is the head of the finance team | 2026-11-21T09:30:00Z |
    And on the user's next message, a memory search for "comite" tells the model "No memory matches comite."

  Scenario: deleting a memory that does not exist fails with the code memory.not_found
    Given the model saved the memory "Paul is the head of the finance team" in an earlier conversation
    When the user deletes the memory with the id "999"
    Then the deletion fails with the error code "memory.not_found" for the id "999"
    And the memory list shows exactly:
      | text                                 | saved at             |
      | Paul is the head of the finance team | 2026-11-21T09:30:00Z |

  Scenario: with the module disabled, its tools are not offered but the memories can still be listed and deleted
    Given the model saved the memory "Claire prefers the Comité meetings on Monday" in an earlier conversation
    And the model saved the memory "Paul is the head of the finance team" in an earlier conversation
    And the user disabled the memory module in the settings
    When the user deletes the memory "Paul is the head of the finance team" from the memory list
    Then the memory list shows exactly:
      | text                                         | saved at             |
      | Claire prefers the Comité meetings on Monday | 2026-11-21T09:30:00Z |
    And on the user's next message, the model is offered neither "memory.save" nor "memory.search"
