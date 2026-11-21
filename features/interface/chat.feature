# language: en
@E7-3
Feature: Chat sessions
  A message runs the agent on the conversation's model; the conversation is
  saved with its answer, and the user can stop the agent at any time.

  Scenario: the first message names the conversation and is saved with the answer
    Given a new conversation
    And the model answers "Four tasks remain."
    When I send "Prepare Friday's committee" and wait for the answer
    Then the conversation is titled "Prepare Friday's committee"
    And the saved conversation has 2 messages, the last one reading "Four tasks remain."
    And the text "Four tasks remain." was streamed to the interface

  Scenario: stopping the agent takes effect immediately and keeps the message
    Given a new conversation
    And the model keeps thinking until it is stopped
    When I send "Long task"
    And I stop the agent
    Then the request ends with the error code "cancelled"
    And the saved conversation keeps the message "Long task"

  Scenario: a second message while the agent works is refused
    Given a new conversation
    And the model keeps thinking until it is stopped
    When I send "Long task"
    And I send "Another one" while the agent works
    Then the second message is refused with the error code "agent.busy"
