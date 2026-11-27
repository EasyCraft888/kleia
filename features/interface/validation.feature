# language: en
@E7-6
Feature: Validation through the interface
  A tool set to "confirm" waits for the user's answer given in the
  interface. No answer, no execution.

  Background:
    Given the tool "email.send" is set to "confirm"

  Scenario: the user approves: the tool runs
    When the agent calls "email.send"
    Then a validation of "email.send" is pending in the interface
    When the user approves it
    Then "email.send" ran 1 time

  Scenario: the user refuses with a note: the tool does not run
    When the agent calls "email.send"
    And the user refuses it with the note "not now"
    Then "email.send" ran 0 times
    And the call ends "rejected" with the note "not now"

  Scenario: no answer, no execution
    When the agent calls "email.send"
    And the request is stopped before any answer
    Then "email.send" ran 0 times
    And no validation is pending any more

  @E2-9 @E27-5
  Scenario: a tainted conversation offers "always, even in contaminated conversations" instead of "session", flagged as tainted
    When the agent calls "email.send" in a tainted conversation
    Then the pending validation offers the scopes "once", "conversation" and "defaults", flagged as tainted
