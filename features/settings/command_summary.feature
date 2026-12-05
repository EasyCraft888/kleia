# language: en
@F15-6
Feature: The light model summarizes the command to confirm
  While the user reads a confirmation that shows a command or a script, a
  model sums it up in one or two sentences (ADR 0070). The light model
  writes it, under its switch "command_summaries" (ADR 0098), never the
  conversation's model nor the default one. With no light model, or the
  switch off, no summary is announced: the confirmation shows the command
  alone. The summary is advice: the command is what is shown and what runs,
  the policy decides, and the summary is never journaled.

  The scenarios drive the real explainer, the light model helper and the
  Hub behind a real core, on a real configuration file. No built-in tool
  shows a command any more (ADR 0086): a test tool puts one in its
  confirmation. The models are fakes.

  Background:
    Given a configuration file with the provider "lmstudio"
    And the default model is "anthropic/claude"

  Scenario: the light model writes the summary, the default model is never asked
    Given the light model "lmstudio" answers "Deletes the build folder."
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "command_summaries" on
    When a tool asks to confirm the command "rm -rf build"
    Then the confirmation shows the command "rm -rf build"
    And the confirmation carries the summary "Deletes the build folder."
    And only the model "lmstudio/qwen3-4b" was asked
    And the light model was asked about "rm -rf build", as data and with no tool
    And the usage of "lmstudio" "qwen3-4b" is recorded with no conversation
    And the command ran, journaled without the summary "Deletes the build folder."

  Scenario: with no light model, the confirmation shows the command alone
    Given the light model "lmstudio" answers "Deletes the build folder."
    When a tool asks to confirm the command "rm -rf build"
    Then the confirmation shows the command "rm -rf build"
    And the confirmation announces no summary
    And the light model received no request
    And the command ran, journaled without any summary

  Scenario: with the switch off, the confirmation shows the command alone
    Given the light model "lmstudio" answers "Deletes the build folder."
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "command_summaries" off
    When a tool asks to confirm the command "rm -rf build"
    Then the confirmation shows the command "rm -rf build"
    And the confirmation announces no summary
    And the light model received no request
    And the command ran, journaled without any summary

  Scenario: when the light model fails, the confirmation goes on without a summary
    Given the light model "lmstudio" fails with the code "model.unreachable"
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "command_summaries" on
    When a tool asks to confirm the command "ls"
    Then the confirmation ends up with no summary
    And only the model "lmstudio/qwen3-4b" was asked
    And the command ran, journaled without any summary
