# language: en
Feature: Action journal
  Every tool call is traced in the journal. The full content is kept only in
  debug mode, and for a limited time.

  @E6-3
  Scenario: by default, only the metadata are recorded
    Given a journal outside debug mode
    When sending an email to "claire@example.com" is journaled with its full content
    Then the journal contains the tool, the decision, the outcome and the call chain
    And the journal does not contain the full content

  @E6-3
  Scenario: in debug mode, the full content is recorded
    Given a journal in debug mode
    When sending an email to "claire@example.com" is journaled with its full content
    Then the journal contains the full content

  @E6-3
  Scenario: entries that are too old are purged automatically
    Given a journal kept for 30 days
    And an action journaled 31 days ago
    And an action journaled 2 days ago
    When a new action is journaled
    Then the journal contains 2 entries
