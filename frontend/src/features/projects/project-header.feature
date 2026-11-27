# language: en
@E30-9
Feature: Header of the project page
  The header of a project page renames, archives and deletes the project.
  Deleting a project that holds conversations first asks whether to move
  them out of the project or to delete them too.

  Scenario: rename the project
    Given the project "Acme" with no conversation
    When I rename the project to "Acme Corp"
    Then the header shows "Acme Corp"

  Scenario: archive the project
    Given the project "Acme" with no conversation
    When I archive the project
    Then the header says the project is archived
    And the project can be unarchived

  Scenario: delete an empty project after confirming
    Given the project "Acme" with no conversation
    When I delete the project and confirm
    Then the project is deleted with no question about conversations
    And the page of the project is left

  Scenario: delete a project and move its conversations out
    Given the project "Acme" with 2 conversations
    When I delete the project and choose "Move them out of the project"
    Then the dialog said "“Acme” holds 2 conversations. What becomes of them?"
    And the project is deleted, its conversations "moved out"

  Scenario: delete a project with its conversations
    Given the project "Acme" with 2 conversations
    When I delete the project and choose "Delete them too"
    Then the project is deleted, its conversations "deleted"
