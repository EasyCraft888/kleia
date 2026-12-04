# language: en
@E26-4
Feature: Conversation panel in the shell
  A control of the conversation header opens the panel of the active
  conversation in the side panel, next to the help, module and costs views.
  It follows the active conversation; a file it lists opens in the preview,
  and its Settings tab holds the conversation's model.

  Background:
    Given the conversation "Budget" wrote "/Users/me/Documents/budget.xlsx"
    And the conversation "Trip" wrote "/Users/me/Documents/trip.md"

  Scenario: the header control opens the panel beside the other views
    When I open the conversation "Budget"
    And I click "Conversation settings" in the header
    Then the side panel "Conversation" shows the tab "Files"
    When I open "Help" from the sidebar
    Then the side panel "Help" is shown
    When I click "Conversation settings" in the header
    Then the conversation panel is shown again

  Scenario: the panel follows the active conversation
    When I open the conversation "Budget"
    And I click "Conversation settings" in the header
    Then the files written list "budget.xlsx"
    When I switch to the conversation "Trip"
    Then the files written now list "trip.md"

  Scenario: a file written opens in the preview
    When I open the conversation "Trip"
    And I click "Conversation settings" in the header
    And I click the file "trip.md"
    Then the side panel "trip.md" is shown

  Scenario: the Settings tab holds the model of the conversation
    Given the conversation "Budget" uses "claude-sonnet-5-5"
    When I open the conversation "Budget"
    And I click "Conversation settings" in the header
    And I choose the tab "Settings"
    Then the model selector shows "claude-sonnet-5-5"

  @E26-7
  Scenario: a file opened from the Files tab goes back to the conversation panel
    Given I opened the file "trip.md" from the Files tab of the conversation "Trip"
    When I click "Back to the conversation" in the side panel
    Then the conversation panel is shown again

  @E26-7
  Scenario: a file opened from the thread has no way back, even with the conversation panel open
    Given the assistant of the conversation "Trip" found the file "/Users/me/Documents/trip.md"
    And I opened the conversation panel of "Trip"
    When I click the result "trip.md" in the thread
    Then the side panel "trip.md" is shown with no "Back to the conversation"
