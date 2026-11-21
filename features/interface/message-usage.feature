# language: en
@E7-14
Feature: Per-message usage on the backend side
  Each model call's tokens and cost are stored with the assistant message
  that it produced, computed at the time of the exchange.

  Background:
    Given the remote model "claude-sonnet-5-5" priced at 3 per million input tokens and 15 per million output tokens
    And the model calls a tool then answers, each call using 1000 input and 200 output tokens

  Scenario: each model call's cost is stored with its message and survives reopening
    When the user sends "List my tasks" in a new conversation
    And the conversation is reopened
    Then the answer has 2 calls of 1000 → 200 tokens costing 0.006 each

  Scenario: the per-message costs add up to the conversation total
    When the user sends "List my tasks" in a new conversation
    Then the costs of the messages add up to the total shown in the conversation header

  Scenario: changing the price grid later does not change the stored costs
    When the user sends "List my tasks" in a new conversation
    And the price grid changes to 30 per million input tokens
    And the conversation is reopened
    Then the answer has 2 calls of 1000 → 200 tokens costing 0.006 each
