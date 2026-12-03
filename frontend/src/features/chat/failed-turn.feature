# language: en
@F1-1
Feature: A failed answer can be retried
  An answer that failed keeps its error under it, also once the conversation
  is reopened. The last one offers to resume where it stopped: "Retry" after
  an error or a stop, "Continue" after the turn limit. An older failed answer
  stays shown, with nothing to resume.

  Scenario: a reopened failed answer shows its error and offers to retry
    Given a conversation whose last answer failed with the error code "model.failed"
    When the conversation is opened
    Then the message "The model provider returned an error." is shown under the answer
    And a "Retry" button is shown

  Scenario: Retry resumes the failed answer, which is written again
    Given a conversation whose last answer failed with the error code "model.failed"
    And the conversation is opened
    When I click "Retry"
    Then the conversation is resumed
    And the message "The model provider returned an error." is no longer shown
    And a "Stop" button is shown

  Scenario: after the turn limit, the action reads "Continue"
    Given a conversation whose last answer failed with the error code "agent.turn_limit" and "max" = "20"
    When the conversation is opened
    Then the message "The assistant stopped after 20 steps without a final answer." is shown under the answer
    And a "Continue" button is shown
    And no "Retry" button is shown

  Scenario: a stopped answer reads "Stopped." and offers to retry
    Given a conversation whose last answer failed with the error code "cancelled"
    When the conversation is opened
    Then the message "Stopped." is shown under the answer
    And a "Retry" button is shown

  Scenario: an older failed answer offers nothing to resume
    Given a conversation whose first answer failed with the error code "model.failed", then answered "Here is your week."
    When the conversation is opened
    Then the message "The model provider returned an error." is shown under the answer
    And neither a "Retry" nor a "Continue" button is shown
