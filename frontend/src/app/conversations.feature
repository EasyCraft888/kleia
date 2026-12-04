# language: en
@E7-2
Feature: Conversation list
  The sidebar lists the conversations, pinned first then recent. They can be
  created, opened, searched, pinned, renamed and deleted.

  Scenario: create a conversation
    Given there is no conversation
    When I start a new conversation
    Then "New conversation" is listed under "Recent"
    And "New conversation" is the active conversation

  Scenario: open a conversation
    Given the conversations "Budget Q1" and "Lyon trip"
    When I open "Lyon trip"
    Then "Lyon trip" is the active conversation
    And the conversation header shows "Lyon trip"

  Scenario: pin a conversation
    Given the conversations "Budget Q1" and "Lyon trip"
    When I pin "Lyon trip"
    Then "Lyon trip" is listed under "Pinned"
    And "Budget Q1" is listed under "Recent"

  Scenario: rename a conversation
    Given the conversations "Budget Q1" and "Lyon trip"
    When I rename "Lyon trip" to "Trip to Lyon"
    Then "Trip to Lyon" is listed under "Recent"

  Scenario: delete a conversation after confirming
    Given the conversations "Budget Q1" and "Lyon trip"
    When I delete "Lyon trip" and confirm
    Then "Lyon trip" is no longer listed
    And "Budget Q1" is listed under "Recent"

  Scenario: cancelling the deletion keeps the conversation
    Given the conversations "Budget Q1" and "Lyon trip"
    When I delete "Lyon trip" and cancel
    Then "Lyon trip" is listed under "Recent"

  Scenario: deleting the active conversation goes back to an empty chat
    Given the conversations "Budget Q1" and "Lyon trip"
    And I opened "Lyon trip"
    When I delete "Lyon trip" and confirm
    Then "Lyon trip" is no longer listed
    And the conversation header shows "New conversation"

  Scenario: search a conversation with ⌘K
    Given the conversations "Budget Q1" and "Lyon trip"
    When I press ⌘K and search "budget"
    And I choose "Budget Q1" in the results
    Then "Budget Q1" is the active conversation

  Scenario: a tainted conversation is flagged
    Given the tainted conversation "Supplier reminders"
    Then "Supplier reminders" carries the "External content" icon

  Scenario Outline: dates are relative and localized
    Given a conversation updated <when>
    When the list is shown in "<locale>"
    Then its date reads "<label>"

    Examples:
      | when            | locale | label     |
      | today at 09:20  | en     | 09:20     |
      | yesterday       | en     | yesterday |
      | yesterday       | fr     | hier      |
      | last Monday     | en     | Mon       |
      | last Monday     | fr     | lun.      |

  # F1-10: a failed action on a conversation says why, from its error code,
  # in a notice instead of only in the logs.
  @F1-10
  Scenario Outline: a conversation action that fails says why
    Given the conversations "Budget Q1" and "Lyon trip"
    And <operation> a conversation fails with the error code "<code>"
    When I <action>
    Then the notice "<notice>" is shown

    Examples:
      | operation | code                   | action                               | notice                                              |
      | creating  | internal               | start a new conversation             | Something went wrong. The details are in the logs. |
      | pinning   | conversation.not_found | pin "Lyon trip"                      | This conversation no longer exists.                 |
      | renaming  | conversation.not_found | rename "Lyon trip" to "Trip to Lyon" | This conversation no longer exists.                 |
      | deleting  | conversation.not_found | delete "Lyon trip" and confirm       | This conversation no longer exists.                 |
