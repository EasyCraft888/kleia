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

  # F1-10: the thread follows a streaming answer only while I read its
  # bottom. The window shows 400 px of a 2000 px thread, and each chunk the
  # assistant streams makes it 200 px taller.
  @F1-10
  Scenario: the thread follows the answer while I read its bottom
    Given an open conversation
    And I sent "Prepare Friday's committee"
    And the thread is taller than the window and I am at its bottom
    When the assistant streams "Four tasks"
    Then the thread shows its bottom
    And no "New messages" button is shown

  @F1-10
  Scenario: scrolling up stops following and offers the new messages
    Given an open conversation
    And I sent "Prepare Friday's committee"
    And the thread is taller than the window and I scrolled up to read
    When the assistant streams "Four tasks"
    Then the thread stays where I was reading
    And a "New messages" button is shown

  @F1-10
  Scenario: the New messages button takes me back to the bottom
    Given an open conversation
    And I sent "Prepare Friday's committee"
    And the thread is taller than the window and I scrolled up to read
    And the assistant streamed "Four tasks"
    When I click "New messages"
    Then the thread shows its bottom
    And no "New messages" button is shown

  @F1-10
  Scenario: sending a message follows the thread again
    Given an open conversation
    And I sent "Prepare Friday's committee"
    And the assistant finished its answer "Four tasks remain."
    And the thread is taller than the window and I scrolled up to read
    When I send "Which one is urgent?"
    Then the thread shows its bottom
