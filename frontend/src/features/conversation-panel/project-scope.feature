# language: en
@E30-4
Feature: Search scope of a project conversation in the panel
  A conversation in a project searches the project's scope: the Sources tab
  of the conversation panel shows it, read-only, and offers no choice.

  Scenario: a project conversation shows its project's scope, read-only
    Given the conversation "c1" in a project searching the scope "Apollo"
    When I open the Sources tab of the conversation panel
    Then the panel says "This conversation is in a project: it searches the project’s scope."
    And the search scope "Apollo" is shown and cannot be changed

  Scenario: a project conversation on the default scope says so
    Given the conversation "c1" in a project searching the default scope "Everything"
    When I open the Sources tab of the conversation panel
    Then the search scope "Use my default (Everything)" is shown and cannot be changed
