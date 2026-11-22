# language: en
@E18-6
Feature: Skills saved from the editor
  The editor of Settings › Skills saves through Kleia's skills service: a
  new skill is the user's own text, enabled at once; an edit keeps the
  other keys of the front matter. A saved skill is in the agent's index at
  the next message.

  Scenario: a skill created in the editor is in the next index
    Given the model replies "Hello" without loading a skill
    When the user saves in the editor the new skill "weekly-review" described "Run the weekly review." with the instructions "List the tasks."
    And the user asks "Hi"
    Then the system prompt lists the skills:
      | name          | description            |
      | weekly-review | Run the weekly review. |

  Scenario: an edit keeps the keys the editor does not show
    Given the user creates the skill:
      """
      ---
      name: weekly-review
      description: Run the weekly review.
      license: MIT
      allowed-tools: tasks.list
      ---
      List the tasks.
      """
    When the user saves in the editor the skill "weekly-review" as "friday-review" described "The Friday review." with the instructions "Start with the calendar."
    Then the skill file "friday-review/SKILL.md" starts with "---\nname: friday-review\ndescription: The Friday review.\nlicense: MIT\nallowed-tools: tasks.list\n---\nStart with the calendar."
    And the skills are:
      | name          | enabled | origin  |
      | friday-review | yes     | created |
