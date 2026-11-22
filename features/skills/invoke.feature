# language: en
@E18-8
Feature: Invoke a skill from the composer
  The user can force a skill for a message, from the composer, instead of
  waiting for the assistant to pick one. The skill is loaded for that
  message before the model is called: skills.load runs with the user as
  the caller, through the security core and the journal, and the call and
  its result join the history, so the model reads the instructions without
  having to decide, and the thread shows which skill was used.

  Background:
    Given the user created the skill "weekly-review" described "Run the weekly review." with the instructions "List the open tasks first."

  Scenario: the invoked skill is loaded before the model answers
    Given the model replies "Here is your review." without loading a skill
    When the user asks "Let's go" with the skill "weekly-review"
    Then the first model request already holds the instructions "List the open tasks first."
    And the model was called once
    And the journal records the call of "skills.load" by the user, decided "auto"
    And the thread shows that the skill "weekly-review" was used

  Scenario Outline: the same with every provider, from replayed responses
    Given the provider "<provider>" replays an answer
    When the user asks "Let's go" with the skill "weekly-review"
    Then the first provider request returns "List the open tasks first." for the call "skill-weekly-review"

    Examples:
      | provider   |
      | Anthropic  |
      | OpenRouter |
      | LM Studio  |
