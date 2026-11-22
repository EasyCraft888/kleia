# language: en
@E9-4
Feature: Memory list
  Below the settings of the memory module (Settings › Modules › Memory),
  the user sees every memory Kleia saved: its text and the day it was
  saved. Each memory can be deleted, after a confirmation; deleting is
  permanent. There is no edit, no delete-all and no search in this list.

  Scenario: the list shows the text and the saved date of each memory
    Given Kleia holds the memories
      | id | text                                         | saved at             |
      | 1  | Claire prefers the Comité meetings on Monday | 2026-11-21T12:00:00Z |
      | 2  | Paul is the head of the finance team         | 2026-10-03T12:00:00Z |
    When the user opens the memory list
    Then the list shows
      | text                                         | saved on     |
      | Claire prefers the Comité meetings on Monday | Nov 21, 2026 |
      | Paul is the head of the finance team         | Oct 3, 2026  |

  Scenario: deleting a memory asks for confirmation first
    Given Kleia holds the memories
      | id | text                                         | saved at             |
      | 1  | Claire prefers the Comité meetings on Monday | 2026-11-21T12:00:00Z |
    And the user opened the memory list
    When the user clicks "Delete" on the memory "Claire prefers the Comité meetings on Monday"
    Then a confirmation "Delete this memory?" shows "Claire prefers the Comité meetings on Monday"
    And no memory is deleted yet

  Scenario: confirming the deletion removes the memory from the list
    Given Kleia holds the memories
      | id | text                                         | saved at             |
      | 1  | Claire prefers the Comité meetings on Monday | 2026-11-21T12:00:00Z |
      | 2  | Paul is the head of the finance team         | 2026-10-03T12:00:00Z |
    And the user asked to delete the memory "Claire prefers the Comité meetings on Monday"
    When the user confirms with "Delete"
    Then Kleia was asked to delete the memory "1" only
    And the list no longer shows "Claire prefers the Comité meetings on Monday"
    And the list still shows "Paul is the head of the finance team"

  Scenario: without any memory, the list says so
    Given Kleia holds no memory
    When the user opens the memory list
    Then the list shows "No memory saved yet."

  Scenario: a memory that no longer exists is reported, then the list reloads
    Given Kleia holds the memories
      | id | text                                         | saved at             |
      | 1  | Claire prefers the Comité meetings on Monday | 2026-11-21T12:00:00Z |
      | 2  | Paul is the head of the finance team         | 2026-10-03T12:00:00Z |
    And the memory "1" was deleted elsewhere, so deleting it fails with the code "memory.not_found"
    And the user asked to delete the memory "Claire prefers the Comité meetings on Monday"
    When the user confirms with "Delete"
    Then the error "This memory no longer exists." is shown
    And the list was reloaded from Kleia
    And the list no longer shows "Claire prefers the Comité meetings on Monday"
