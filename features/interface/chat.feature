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

  @E7-5
  Scenario: the next message uses the model chosen for the conversation
    Given a new conversation
    And the model answers "ok"
    When I switch the conversation to the model "claude-opus-5-5" of "anthropic"
    And I send "hi" and wait for the answer
    Then the model received a request for "claude-opus-5-5"
    And the conversation is saved with the model "claude-opus-5-5"

  @E7-7
  Scenario: a tainted conversation is reopened tainted
    Given a new conversation
    And the conversation was tainted by external content
    When the interface reopens the conversation
    Then the interface shows it as tainted
