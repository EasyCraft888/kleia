# language: en
Feature: Search scope of a conversation
  A conversation may choose the search scope its knowledge search runs in
  (ADR 0064, ADR 0069): the choice is one of its settings, set by the user
  only. Without a choice, the default scope applies. The model neither reads
  nor changes the choice: the tool has no scope argument. A scope deleted
  since falls back to the default one, and the conversation's settings say
  so. An incognito conversation keeps its choice in memory only.

  Background:
    Given the search scopes, the first being the default one:
      | id      | name       | folder           |
      | default | Everything | /Users/me/Notes  |
      | apollo  | Apollo     | /Users/me/Apollo |
    And the indexed passages of the search scopes:
      | file                     | text                         |
      | /Users/me/Notes/plan.md  | The holiday plan for August  |
      | /Users/me/Apollo/plan.md | The Apollo launch plan       |

  @E26-8
  Scenario: a conversation with a chosen scope searches only that scope
    Given the user starts the conversation "launch"
    And the user chooses the search scope "apollo" for the conversation "launch"
    When knowledge.search runs in the conversation "launch" for "plan"
    Then the search finds only passages of "/Users/me/Apollo/plan.md"

  @E26-8
  Scenario: another conversation still searches the default scope
    Given the user starts the conversation "launch"
    And the user starts the conversation "other"
    And the user chooses the search scope "apollo" for the conversation "launch"
    When knowledge.search runs in the conversation "other" for "plan"
    Then the search finds only passages of "/Users/me/Notes/plan.md"

  @E26-8
  Scenario: a conversation without a choice searches the default scope
    Given the user starts the conversation "launch"
    When knowledge.search runs in the conversation "launch" for "plan"
    Then the search finds only passages of "/Users/me/Notes/plan.md"
    And the settings of the conversation "launch" name no search scope

  @E26-8
  Scenario: a deleted scope falls back to the default one, and the settings say so
    Given the user starts the conversation "launch"
    And the user chooses the search scope "apollo" for the conversation "launch"
    When the user deletes the search scope "apollo"
    And knowledge.search runs in the conversation "launch" for "plan"
    Then the search finds only passages of "/Users/me/Notes/plan.md"
    And the settings of the conversation "launch" report the search scope "apollo" as missing

  @E26-8
  Scenario: choosing a scope that does not exist is refused
    Given the user starts the conversation "launch"
    When the user chooses the search scope "nowhere" for the conversation "launch"
    Then the choice of scope is refused with "knowledge.scope_not_found"
    And the settings of the conversation "launch" name no search scope

  @E26-8
  Scenario: an incognito conversation keeps its choice in memory only
    Given the user starts the incognito conversation "secret"
    And the user chooses the search scope "apollo" for the conversation "secret"
    When knowledge.search runs in the conversation "secret" for "plan"
    Then the search finds only passages of "/Users/me/Apollo/plan.md"
    And kleia.db holds no settings for the conversation "secret"

  @E26-8
  Scenario: the model cannot name another scope
    Given the user starts the conversation "launch"
    And the user chooses the search scope "apollo" for the conversation "launch"
    When the model calls knowledge.search in the conversation "launch" with the arguments:
      """
      {"query": "plan", "scope": "default"}
      """
    Then the call is refused for invalid arguments
    And the knowledge.search tool offers no scope argument
