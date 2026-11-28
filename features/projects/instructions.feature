# language: en
Feature: Instructions and model of a project
  A project's instructions (ADR 0082) are the user's text for the model in
  every conversation of the project: they are added to the system prompt
  after the global prompt and before the conversation's own instructions,
  read at each message, so a change of the project applies from the next
  one. A project may name a model: a new conversation in the project starts
  on it while it is usable, else on the default model. Moving a
  conversation into the project switches it to that model; moving it out
  leaves its model.

  Background:
    Given the models offered to the projects are "anthropic/claude-sonnet-5-5", the default, and "anthropic/claude-opus-5-5"
    And the project "Acme" exists

  @E30-6
  Scenario: the project's instructions come between the global and the conversation's
    Given the user sets the instructions of the project "Acme" to "Write for the Acme team."
    And the user starts a conversation in the project "Acme"
    And the own instructions of that project conversation are "Answer in French."
    When the user writes "Hello" in the project conversation
    Then the system prompt of that project message is:
      """
      You are Kleia.

      The user's instructions for this project:
      Write for the Acme team.

      The user's instructions for this conversation:
      Answer in French.
      """

  @E30-6
  Scenario: changed project instructions apply from the next message
    Given the user sets the instructions of the project "Acme" to "Write for the Acme team."
    And the user starts a conversation in the project "Acme"
    And the user writes "Hello" in the project conversation
    When the user sets the instructions of the project "Acme" to "Keep it short."
    And the user writes "Hello again" in the project conversation
    Then the system prompt of that project message is:
      """
      You are Kleia.

      The user's instructions for this project:
      Keep it short.
      """

  @E30-6
  Scenario: a new conversation in the project starts on the project's model
    Given the user sets the model of the project "Acme" to "anthropic/claude-opus-5-5"
    When the user starts a conversation in the project "Acme"
    Then the project conversation runs on "anthropic/claude-opus-5-5"
    And the next project message is sent to "claude-opus-5-5"

  @E30-6
  Scenario: a project model no longer offered falls back to the default
    Given the user sets the model of the project "Acme" to "anthropic/claude-opus-5-5"
    And the models offered to the projects are now "anthropic/claude-sonnet-5-5" only
    When the user starts a conversation in the project "Acme"
    Then the project conversation runs on "anthropic/claude-sonnet-5-5"

  @E30-6
  Scenario: moving a conversation into the project switches it to the project's model
    Given a conversation in no project
    And the user sets the model of the project "Acme" to "anthropic/claude-opus-5-5"
    When the user moves the conversation to the project "Acme"
    Then the project conversation runs on "anthropic/claude-opus-5-5"
    And the user is told the move changed the model of the conversation

  @E30-6
  Scenario: moving a conversation out of the project keeps its model
    Given the user sets the model of the project "Acme" to "anthropic/claude-opus-5-5"
    And the user starts a conversation in the project "Acme"
    When the user moves the conversation to no project
    Then the project conversation runs on "anthropic/claude-opus-5-5"
    And the user is told the move did not change the model of the conversation
