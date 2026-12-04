# language: en
@E7-3
Feature: Chat
  The answer is displayed as it streams. While the agent works, a Stop
  button (and Esc) stops it immediately.

  Scenario: the answer is displayed as it streams
    Given an open conversation
    When I send "Prepare Friday's committee"
    Then my message "Prepare Friday's committee" is shown, labelled "You ·"
    When the assistant streams "Four tasks"
    Then the answer reads "Four tasks" and is still being written
    When the assistant streams the rest " remain."
    And the assistant finishes
    Then the answer reads "Four tasks remain." and is complete

  Scenario: the Stop button stops the agent immediately
    Given an open conversation
    When I send "Long task"
    Then a "Stop" button is shown with the "Esc" shortcut
    When I click "Stop"
    Then the agent is cancelled at once

  Scenario: Esc stops the agent
    Given an open conversation
    When I send "Long task"
    And I press Esc
    Then the agent is cancelled at once

  Scenario: the step indicator follows the agent
    Given an open conversation
    When I send "List my tasks"
    And the agent starts the tool "tasks.list"
    Then the step indicator reads "Step 1 · Listing tasks"

  Scenario: an agent error is displayed from its code
    Given an open conversation
    When I send "Loop"
    And the agent stops with the error code "agent.turn_limit" and "max" = "20"
    Then the message "The assistant stopped after 20 steps without a final answer." is shown
    And no "Stop" button is shown

  Scenario: the composer is translated
    Given an open conversation in "fr"
    Then the composer shows "Écrire à l'assistant…" and "@ module · / commande"
