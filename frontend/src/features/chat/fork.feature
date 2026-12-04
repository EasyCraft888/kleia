# language: en
Feature: Forking a conversation from an answer
  A finished answer of the assistant offers "Fork from here": it makes a
  copy of the conversation up to that answer and opens it, so the user can
  try another direction and keep the original as it was. The copy is
  titled after the original, "<title> (fork)", in the language of the
  interface. Only a final answer offers it: not a message of the user, not
  an answer that stopped on a tool call, not a failed answer. A fork that
  cannot be made says why, and the conversation stays open as it was.

  Background:
    Given a saved conversation "Trip":
      | author    | text                  | tool call     | failure              | forkable |
      | user      | Plan a trip to Lisbon |               |                      |          |
      | assistant | Three days in Lisbon. |               |                      | yes      |
      | user      | Check my calendar     |               |                      |          |
      | assistant | Let me look.          | calendar.list |                      |          |
      | user      | Book the hotel        |               |                      |          |
      | assistant |                       |               | provider.unavailable |          |

  @F1-7
  Scenario: only a finished answer offers to fork from it
    When the conversation is opened
    Then only the answer "Three days in Lisbon." offers "Fork from here"

  @F1-7
  Scenario: forking makes a copy up to the answer and opens it
    Given the conversation is opened
    And the fork will be the conversation "c2"
    When I click "Fork from here" on the answer "Three days in Lisbon."
    Then the conversation is forked from the answer "Three days in Lisbon." under the title "Trip (fork)"
    And the conversation "c2" is opened

  @F1-7
  Scenario: the title of the copy follows the language of the interface
    Given the interface is in French
    And the conversation is opened
    When I click "Dupliquer à partir d'ici" on the answer "Three days in Lisbon."
    Then the conversation is forked from the answer "Three days in Lisbon." under the title "Trip (copie)"

  @F1-7
  Scenario: a fork that cannot be made says why, and the conversation stays open
    Given the conversation is opened
    And the forks are refused with the error code "conversation.not_found"
    When I click "Fork from here" on the answer "Three days in Lisbon."
    Then the notice "This conversation no longer exists." is shown
    And no other conversation is opened
