# language: en
@E30-4
Feature: Search scope of a project
  The Scope section of the project page names the search scope its
  conversations search: one of the user's scopes, or the user's default.
  The user can also create a scope for the project, named after it, whose
  sources are edited in Settings. A scope deleted since is reported.

  Background:
    Given the project "Acme"
    And the search scopes "Everything", the default, and "Apollo"

  Scenario: pick a scope for the project, then go back to the default
    When I open the Scope section of the project
    Then the project scope picker offers "Use my default (Everything)", "Everything" and "Apollo"
    When I pick the project scope "Apollo"
    Then the scope of the project is saved as "s-apollo"
    When I pick the project scope "Use my default (Everything)"
    Then the scope of the project is saved as ""

  Scenario: create a scope for the project
    When I open the Scope section of the project
    And I click "Create a scope for this project"
    Then a search scope named "Acme" is created
    And the scope of the project is saved as "s-new"

  Scenario: a deleted project scope is reported
    Given the project's scope was deleted since
    When I open the Scope section of the project
    Then the section shows "The scope of this project was deleted: your default scope applies."
    And the project scope picker shows "Use my default (Everything)"
