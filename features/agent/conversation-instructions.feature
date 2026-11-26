# language: en
Feature: Conversation instructions in the prompt
  A conversation's own instructions (ADR 0069) are the user's text for the
  model: they are added to the system prompt of every message of that
  conversation, after the global prompt, the skills index and the
  scratchpad recall. They are read at each message, so a change applies
  from the next one. Another conversation does not get them.

  @E26-5
  Scenario: the instructions reach the system prompt after the global prompt
    Given the instructions of this conversation are "Answer in French."
    And the scratchpad of this conversation holds "3/10 emails done" since "2026-11-24T09:00:00Z"
    When the user writes "Hello" in this conversation
    Then the system prompt of that message is:
      """
      You are Kleia.

      This conversation has a scratchpad (16 bytes, updated 2026-11-24T09:00:00Z): your working notes for it. Call scratchpad.read before resuming a task.

      The user's instructions for this conversation:
      Answer in French.
      """

  @E26-5
  Scenario: a conversation without instructions sends the prompt unchanged
    When the user writes "Hello" in this conversation
    Then the system prompt of that message is:
      """
      You are Kleia.
      """

  @E26-5
  Scenario: changed instructions apply from the next message
    Given the instructions of this conversation are "Answer in French."
    And the user writes "Hello" in this conversation
    When the instructions of this conversation become "Answer in English."
    And the user writes "Hello again" in this conversation
    Then the system prompt of that message is:
      """
      You are Kleia.

      The user's instructions for this conversation:
      Answer in English.
      """

  @E26-5
  Scenario: another conversation does not get them
    Given the instructions of this conversation are "Answer in French."
    When the user switches to a fresh conversation
    And the user writes "Hello" in this conversation
    Then the system prompt of that message is:
      """
      You are Kleia.
      """

  @E26-5
  Scenario: an incognito conversation's instructions reach its prompt
    Given the user switches to a fresh incognito conversation
    And the instructions of this conversation are "Keep it short."
    When the user writes "Hello" in this conversation
    Then the system prompt of that message is:
      """
      You are Kleia.

      The user's instructions for this conversation:
      Keep it short.
      """
