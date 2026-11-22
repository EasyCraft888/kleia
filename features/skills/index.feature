# language: en
@E18-3
Feature: Skill index and on-demand loading
  At each message, the assistant receives a compact index of the enabled
  skills in its system prompt: one line per skill, its name and its
  description, nothing else (ADR 0017). It loads the instructions of a skill
  only when it needs them, with the tool skills.load, which goes through the
  security core like any tool: read-only, automatic, journaled. With no
  enabled skill, the request is exactly what it was before skills existed.

  Background:
    Given the user created the skill "weekly-review" described "Run the user's weekly review, every Friday." with the instructions "List the open tasks, then the notes of the week."
    And the user created the skill "email-drafts" described "Draft emails in the user's style." with the instructions "Short sentences, no jargon."
    And the user created the skill "travel" described "Plan a trip." with the instructions "Ask for the dates first."
    And the user disables the skill "travel"

  Scenario: the index lists the enabled skills, not their instructions
    Given the model replies "Hello" without loading a skill
    When the user asks "Hi"
    Then the system prompt lists the skills:
      | name          | description                                  |
      | email-drafts  | Draft emails in the user's style.            |
      | weekly-review | Run the user's weekly review, every Friday. |
    And the system prompt does not contain "List the open tasks"
    And the system prompt does not contain "travel"
    And the tool "skills.load" is offered to the model

  Scenario: the model loads a skill and receives its instructions
    Given the skill "weekly-review" has the resource "references/template.md" reading "# Week {n}"
    And the model loads the skill "weekly-review"
    When the user asks "Let's do my weekly review"
    Then the skill call succeeds without asking the user
    And the model receives the skill text:
      """
      # Skill weekly-review

      List the open tasks, then the notes of the week.

      Resources (load one with skills.load, its name and the path):
      - references/template.md
      """

  Scenario: the model reads a resource of a skill
    Given the skill "weekly-review" has the resource "references/template.md" reading "# Week {n}"
    And the model loads the resource "references/template.md" of the skill "weekly-review"
    When the user asks "Use the template"
    Then the skill call succeeds without asking the user
    And the model receives the skill text:
      """
      # Week {n}
      """

  Scenario Outline: a disabled, unknown or missing skill returns an error code
    Given the model loads the <what>
    When the user asks "Go"
    Then the skill call fails with "<code>" and the parameters "<params>"

    Examples:
      | what                                                  | code                    | params                                |
      | skill "travel"                                        | skills.disabled         | name=travel                           |
      | skill "nothing-here"                                  | skills.not_found        | name=nothing-here                     |
      | resource "secret.md" of the skill "weekly-review"     | skills.unknown_resource | name=weekly-review, path=secret.md    |

  Scenario: the load goes through the security core
    Given the model loads the skill "email-drafts"
    When the user asks "Write to Anna"
    Then the journal records the call of "skills.load" with the arguments "{"name":"email-drafts"}" decided "auto"

  Scenario: with no enabled skill, nothing changes
    Given the user disables the skill "weekly-review"
    And the user disables the skill "email-drafts"
    And the model replies "Hello" without loading a skill
    When the user asks "Hi"
    Then the system prompt is the one without skills
    And the tool "skills.load" is not offered to the model

  Scenario: a skill enabled between two messages is in the next index
    Given the model replies "Hello" without loading a skill
    And the user asks "Hi"
    When the user enables the skill "travel"
    And the model replies "Sure" without loading a skill
    And the user asks "And now?"
    Then the system prompt lists the skills:
      | name          | description                                  |
      | email-drafts  | Draft emails in the user's style.            |
      | travel        | Plan a trip.                                 |
      | weekly-review | Run the user's weekly review, every Friday. |

  Scenario Outline: the same with every provider, from replayed responses
    Given the provider "<provider>" replays a load of the skill "weekly-review" then an answer
    When the user asks "Let's do my weekly review"
    Then the first provider request has the line "- weekly-review: Run the user's weekly review, every Friday." in its system prompt
    And the first provider request declares the tool "skills-load"
    And the second provider request returns "List the open tasks, then the notes of the week." for the call "<call>"

    Examples:
      | provider   | call        |
      | Anthropic  | toolu_skill |
      | OpenRouter | call_skill  |
      | LM Studio  | call_skill  |
