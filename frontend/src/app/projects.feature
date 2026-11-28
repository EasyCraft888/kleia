# language: en
@E30-9
Feature: Projects in the interface
  The sidebar lists the projects with their conversations, the archived
  ones put aside; a project opens on its page, which lists its
  conversations and its settings. The conversation panel shows the project
  of the conversation and moves it, saying what the move removed.

  Scenario: a project lists its conversations in the sidebar
    Given the project "Acme" with the conversation "Kick-off"
    And the conversation "Lyon trip" in no project
    When I unfold the project "Acme" in the sidebar
    Then "Kick-off" is listed under the project "Acme"
    And "Lyon trip" is listed under "Recent"
    And "Kick-off" is not listed under "Recent"

  Scenario: archived projects are put aside
    Given the projects "Acme" and "Globex"
    And the project "Globex" is archived
    When I unfold the archived projects
    Then the project "Globex" is listed under "Archived projects"
    And the only project listed above the archived ones is "Acme"

  Scenario: create a project from the sidebar
    Given the projects "Acme" and "Globex"
    When I create the project "Initech" from the sidebar
    Then the project "Initech" is listed in the sidebar
    And the page of the project "Initech" is shown

  Scenario: a project name already taken is refused
    Given the projects "Acme" and "Globex"
    When I create the project "acme" from the sidebar
    Then the sidebar says "A project is already called “acme”."

  Scenario: the project page shows its conversations and its settings
    Given the project "Acme" with the conversation "Kick-off"
    When I open the project "Acme" from the sidebar
    Then the page of the project "Acme" is shown
    And the page lists the conversation "Kick-off"
    And the page shows the sections "Conversations", "Search scope" and "Working folders"

  Scenario: start a conversation in the project from its page
    Given the project "Acme" with the conversation "Kick-off"
    And I opened the project "Acme"
    When I start a new conversation from the project page
    Then "New conversation" is listed under the project "Acme"
    And "New conversation" is the active conversation

  Scenario: the conversation panel shows the project of the conversation
    Given the project "Acme" with the conversation "Kick-off"
    When I open the settings of the conversation "Kick-off" in its panel
    Then the panel shows the project "Acme"

  Scenario: moving a conversation says what it lost
    Given the projects "Acme" and "Globex"
    And the conversation "Lyon trip" in no project
    And moving into "Globex" removes the rule "files.delete" and the permission of "email.send"
    When I move the conversation "Lyon trip" to the project "Globex" from its panel
    Then the panel shows the project "Globex"
    And the panel says the rule "files.delete" and the permission of "email.send" were removed

  Scenario: a conversation in an unknown project is listed under Recent
    Given the conversation "Old plans" in a project that no longer exists
    When the sidebar is shown
    Then "Old plans" is listed under "Recent"

  Scenario: delete a project with its conversations while one of them is open
    Given the project "Acme" with the conversation "Kick-off"
    And I opened the conversation "Kick-off"
    When I delete the project "Acme" with its conversations from its page
    Then "Kick-off" is no longer listed
    And the conversation header shows "New conversation"
