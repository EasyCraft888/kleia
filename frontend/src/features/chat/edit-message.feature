# language: en
Feature: Editing a message and sending it again
  A message the user sent offers "Edit". The editor takes the message's
  place, holding its text; sending the edit removes everything that followed
  the message, replaces its text and the assistant answers again. Only the
  text changes: the message's attachments stay.

  Actions the assistant took after the message (files written, emails sent)
  are not undone, and the editor says so when tool calls follow the message.
  Edit is not offered while the assistant works. Escape leaves the editor
  without sending anything; Enter sends, Shift+Enter starts a new line.

  Background:
    Given a saved conversation:
      | author    | text                | tool call  |
      | user      | List my files       |            |
      | assistant | a.md and b.md.      | files.list |
      | user      | How many are notes? |            |
      | assistant | One.                |            |

  @F1-6
  Scenario: Edit opens the message in an editor, with no notice when no tool call follows it
    Given the conversation is opened
    When I click "Edit" on my message "How many are notes?"
    Then the editor "Edit your message" holds "How many are notes?" and has the focus
    And the note "Actions the assistant took after this message are not undone: files written or emails sent stay as they are." is not shown

  @F1-6
  Scenario: the editor says that the actions taken after the message are not undone
    Given the conversation is opened
    When I click "Edit" on my message "List my files"
    Then the note "Actions the assistant took after this message are not undone: files written or emails sent stay as they are." is shown

  @F1-6
  Scenario: sending the edit replaces the message and everything after it, and the assistant answers again
    Given the conversation is opened
    And I am editing my message "How many are notes?" to read "How many are images?"
    When I click "Send" in the editor
    Then my message "How many are notes?" is sent again as "How many are images?"
    And the conversation shows "List my files", "a.md and b.md." and "How many are images?"
    And the conversation no longer shows "How many are notes?" nor "One."
    And the assistant is at work

  @F1-6
  Scenario: no message can be edited while the assistant works, and an open editor closes when it starts
    Given the conversation is opened
    And I am editing my message "How many are notes?" to read "How many are images?"
    When I send "Count my scripts" from the composer
    Then no editor is open
    And no "Edit" button is shown

  @F1-6
  Scenario: Escape leaves the editor without sending anything
    Given the conversation is opened
    And I am editing my message "How many are notes?" to read "How many are images?"
    When I press Escape
    Then nothing is sent again
    And the conversation shows "How many are notes?" and "One."
    And no editor is open

  @F1-6
  Scenario: Enter sends the edit and Shift+Enter starts a new line
    Given the conversation is opened
    And I am editing my message "How many are notes?" to read "How many are images?"
    And I hold Shift, press Enter and type "Count the scripts too."
    When I press Enter
    Then my message "How many are notes?" is sent again on two lines, "How many are images?" and "Count the scripts too."

  @F1-6
  Scenario: a refused edit shows its error and the conversation as saved
    Given the conversation is opened
    And the edits are refused with the error code "agent.busy"
    And I am editing my message "How many are notes?" to read "How many are images?"
    When I click "Send" in the editor
    Then the message "The assistant is already working on this conversation." is shown
    And the conversation shows "How many are notes?" and "One."
