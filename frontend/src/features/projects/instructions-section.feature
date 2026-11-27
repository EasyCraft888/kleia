# language: en
@E30-6
Feature: Instructions and model of a project
  The Instructions and model section of the project page holds the
  instructions added to the prompt of every conversation of the project,
  saved with the Save button, and the model its new conversations start
  on, or the default model. A model no longer offered is reported.

  Background:
    Given the project "Acme"
    And the models "claude-sonnet-5-5" and "claude-opus-5-5" of Anthropic are offered

  Scenario: write the project's instructions
    When I open the Instructions and model section of the project
    And I type "Write for the Acme team." as the project's instructions
    And I click "Save"
    Then the instructions of the project are saved as "Write for the Acme team."
    And the section shows "Saved."

  Scenario: choose the project's model, then go back to the default
    When I open the Instructions and model section of the project
    Then the project model picker offers "Use the default model", "claude-sonnet-5-5 (Anthropic)" and "claude-opus-5-5 (Anthropic)"
    When I pick the project model "claude-opus-5-5 (Anthropic)"
    Then the model of the project is saved as "anthropic claude-opus-5-5"
    When I pick the project model "Use the default model"
    Then the model of the project is saved as " "

  Scenario: a project model no longer offered is reported
    Given the project's model "gpt-old" of OpenAI is no longer offered
    When I open the Instructions and model section of the project
    Then the section shows "The model of this project is no longer offered: its new conversations start on the default model."
    And the project model picker shows "Use the default model"
