# language: en
Feature: Token and cost tracking
  The usage of every exchange with a model is recorded with its provider and
  its model; its cost comes from the price list set by the user.

  Background:
    Given the following price list, in euros per million tokens:
      | provider  | model    | input | output |
      | anthropic | claude-* | 3     | 15     |
    And a local provider "lmstudio" at the address "http://localhost:1234/v1"

  @E6-4
  Scenario: the usage is recorded by provider and model
    When the conversation "Follow-ups" uses 1000000 input tokens and 100000 output tokens with "anthropic" "claude-sonnet-5-5"
    Then the usage of "anthropic" is 1000000 input tokens and 100000 output tokens
    And the usage of the model "anthropic/claude-sonnet-5-5" costs €4.50

  @E6-4
  Scenario: a local model costs nothing but its tokens are counted
    When the conversation "Follow-ups" uses 2000000 input tokens and 10000 output tokens with "lmstudio" "qwen-3-32b"
    Then the usage of "lmstudio" is 2000000 input tokens and 10000 output tokens
    And the usage of the model "lmstudio/qwen-3-32b" costs €0.00

  @E6-4
  Scenario: an alert reports that the budget is exceeded, once a month
    Given a monthly budget of €5
    When the conversation "Follow-ups" uses 1000000 input tokens and 100000 output tokens with "anthropic" "claude-sonnet-5-5"
    Then no budget alert is sent
    When the conversation "Follow-ups" uses 1000000 input tokens and 100000 output tokens with "anthropic" "claude-sonnet-5-5"
    And the conversation "Follow-ups" uses 1000000 input tokens and 100000 output tokens with "anthropic" "claude-sonnet-5-5"
    Then a single budget alert is sent
    And the alert only mentions the amounts
