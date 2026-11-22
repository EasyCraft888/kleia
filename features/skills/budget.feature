# language: en
@E18-9
Feature: Skills and the context budget
  The index of the skills and every loaded skill take room in the model's
  context window. Their size is estimated like the rest of the context
  (four characters per token) and recorded with the usage of each model
  call, so the details of a message show it. A skill larger than what
  remains of the context window is refused with an error code, never
  truncated.

  Background:
    Given the user created the skill "weekly-review" described "Run the weekly review." with the instructions "List the open tasks, then the notes of the week."

  Scenario: the usage of each call counts the skills it carried
    Given the model loads the skill "weekly-review"
    When the user asks "Let's do my weekly review"
    Then the first model call of the answer counts the index of the skills only
    And the second model call counts the index and the loaded skill
    And the thread shows the skill tokens of each call

  Scenario: a skill too large for the remaining context is refused
    Given the model's context window is 60 tokens
    And the model loads the skill "weekly-review"
    When the user asks "Let's do my weekly review"
    Then the skill call fails with the code "skills.context_exceeded" for the skill "weekly-review"
    And the model receives no part of the instructions
