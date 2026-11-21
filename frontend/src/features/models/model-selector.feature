# language: en
@E7-5
Feature: Model selector
  Each conversation has its model. Whether it runs locally or remotely is
  always visible, and the conversation's usage is displayed.

  Background:
    Given the remote model "anthropic/claude-sonnet-5-5" and the local model "lmstudio/qwen3-32b"

  Scenario: change the model of a conversation
    Given the conversation uses "claude-sonnet-5-5"
    When I choose "qwen3-32b" in the model selector
    Then the conversation is switched to "lmstudio" / "qwen3-32b"
    And the selector shows "qwen3-32b" with the tag "Local · LM Studio"

  Scenario: a remote model is tagged as such
    Given the conversation uses "claude-sonnet-5-5"
    Then the selector shows "claude-sonnet-5-5" with the tag "Remote"

  Scenario Outline: the usage is formatted for the active locale
    Given the conversation uses "claude-sonnet-5-5" and has used <tokens> tokens for <cost> EUR
    When the header is shown in "<locale>"
    Then the usage reads "<tokensText>" and "<costText>"

    Examples:
      | tokens | cost | locale | tokensText     | costText |
      | 18400  | 0.21 | en     | 18.4K tokens   | €0.21    |
      | 18400  | 0.21 | fr     | 18,4 k tokens  | 0,21 €   |
      | 1200   | 0    | en     | 1.2K tokens    | €0.00    |
