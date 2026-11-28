# language: en
Feature: Search scope of a project
  A project names the search scope of its conversations (ADR 0082, ADR
  0064): knowledge.search in a conversation of the project searches that
  scope, read at each search, so a change of the project applies at once.
  A conversation in no project keeps its own choice, or the default scope.
  A project conversation does not choose its scope: the project's is shown,
  read-only. A project scope deleted since falls back to the default one.

  Background:
    Given the user's rules for projects are:
      | pattern | level |
      | files.* | auto  |
    And the search scopes of the projects, the first being the default one:
      | id      | name       | folder           |
      | default | Everything | /Users/me/Notes  |
      | apollo  | Apollo     | /Users/me/Apollo |
    And the indexed passages of the projects' search scopes:
      | file                     | text                        |
      | /Users/me/Notes/plan.md  | The holiday plan for August |
      | /Users/me/Apollo/plan.md | The Apollo launch plan      |
    And the project "Acme" exists

  @E30-4
  Scenario: a conversation of the project searches the project's scope
    Given the user starts a conversation in the project "Acme"
    And the user sets the search scope of the project "Acme" to "apollo"
    When knowledge.search runs in that conversation for "plan"
    Then the project search finds only passages of "/Users/me/Apollo/plan.md"

  @E30-4
  Scenario: a conversation in no project still searches the default scope
    Given the user sets the search scope of the project "Acme" to "apollo"
    And a conversation in no project
    When knowledge.search runs in that conversation for "plan"
    Then the project search finds only passages of "/Users/me/Notes/plan.md"

  @E30-4
  Scenario: a project conversation cannot choose its own scope and shows the project's
    Given the user sets the search scope of the project "Acme" to "apollo"
    And the user starts a conversation in the project "Acme"
    When the user chooses the search scope "default" in the settings of that conversation
    Then the scope choice of that conversation is refused with the code "settings.scope_set_by_project"
    And the settings of that conversation show the project's search scope "apollo", read-only

  @E30-4
  Scenario: a scope that does not exist cannot be the project's
    When the user sets the search scope of the project "Acme" to "nowhere"
    Then the project change is refused with the code "knowledge.scope_not_found"
    And the project "Acme" names no search scope

  @E30-4
  Scenario: a deleted project scope falls back to the default one
    Given the user sets the search scope of the project "Acme" to "apollo"
    And the user starts a conversation in the project "Acme"
    When the user deletes the projects' search scope "apollo"
    And knowledge.search runs in that conversation for "plan"
    Then the project search finds only passages of "/Users/me/Notes/plan.md"
    And the settings of that conversation report the project's search scope "apollo" as missing
