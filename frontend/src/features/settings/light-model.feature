# language: en
@F15-2
Feature: The light model in the settings
  The "Light model" section chooses the fast and cheap model of the small
  extras (ADR 0098): the suggestion of the next message, the titles of the
  conversations, the summary of a command to confirm. The Kleia toolkit is
  one option of the list, preselected when it offers a light model; the
  configured providers take a model. Each extra has its switch, with a hint
  saying what it sends; without a light model, the switches are disabled
  and the section says to choose one first.

  Background:
    Given the configured provider "lmstudio"

  Scenario: the Kleia toolkit is preselected when it offers a light model
    Given the Kleia toolkit offers a light model
    When I open the section "Light model"
    Then the provider picker shows "Kleia toolkit"
    And the provider picker offers "Kleia toolkit" and "lmstudio"
    And the switch "Suggest my next message" is on and enabled

  Scenario: without a light model, the switches are disabled with a hint
    When I open the section "Light model"
    Then the provider picker shows "None"
    And the section shows "Choose a light model to turn these on."
    And the switch "Suggest my next message" is off and disabled
    And the switch "Title my conversations" is off and disabled
    And the switch "Summarize the commands to confirm" is off and disabled

  Scenario: each switch says what it sends
    When I open the section "Light model"
    Then the section shows "Sends the last message and the last reply of the conversation to the light model."
    And the section shows "Sends the first message and the first reply of a conversation to the light model."
    And the section shows "Sends the command to confirm to the light model."

  Scenario: the user chooses a provider and its model, then turns a switch on
    When I open the section "Light model"
    And I choose "lmstudio" with the model "qwen3-4b" and save
    Then the light model is saved with the provider "lmstudio" and the model "qwen3-4b"
    When I turn on "Title my conversations"
    Then the switch "titles" is saved on
