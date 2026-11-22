# language: en
@E18-2
Feature: Skill store
  Skills are folders in the skills folder of the application's data folder
  (ADR 0017): a SKILL.md whose front matter gives the name, the description
  and optionally a version, then the instructions, plus optional text
  resources. Kleia keeps its own state (enabled, origin) in a separate
  state file, never in the user's SKILL.md. Every operation rereads the
  folder; a skill that breaks the format is refused with an error code and
  its parameters, and nothing is written.

  Scenario: create a skill
    When the user creates the skill:
      """
      ---
      name: weekly-review
      description: Run the user's weekly review, every Friday.
      version: 1.0
      ---
      List the open tasks, then the notes of the week.
      """
    Then the skill store succeeds
    And the skills are:
      | name          | description                                  | version | enabled | origin  |
      | weekly-review | Run the user's weekly review, every Friday. | 1.0     | yes     | created |
    And the skill file "weekly-review/SKILL.md" starts with "---\nname: weekly-review"

  Scenario: a skill with resources
    When the user creates the skill "meeting-notes" with the files:
      | path                    | content                    |
      | references/template.md  | # Meeting of {date}        |
      | references/people.csv   | name,role                  |
    Then the skill store succeeds
    And the skill "meeting-notes" has the resources "references/people.csv, references/template.md"
    And the skill file "meeting-notes/references/template.md" starts with "# Meeting of {date}"

  Scenario Outline: a skill that breaks the format is refused, nothing is written
    When the user creates the skill "<name>" with the files:
      | path   | content   |
      | <path> | <content> |
    Then the skill store refuses with "<code>" and the parameters "<params>"
    And the skills folder holds no skill

    Examples:
      | name          | path              | content            | code                    | params              |
      | Weekly_Review | notes.md          | text               | skills.invalid_name     | name=Weekly_Review  |
      | scripts       | scripts/run.sh    | echo hi            | skills.invalid_file     | path=scripts/run.sh |
      | deep          | a/b/c/d/notes.md  | text               | skills.too_large        | limit=depth, path=a/b/c/d/notes.md |

  Scenario: a skill without SKILL.md is refused
    When the user creates a skill from the files:
      | path      | content |
      | notes.md  | text    |
    Then the skill store refuses with "skills.missing_manifest" and the parameters ""

  Scenario: a skill without description is refused
    When the user creates the skill:
      """
      ---
      name: no-description
      ---
      Do something.
      """
    Then the skill store refuses with "skills.invalid_manifest" and the parameters "field=description"
    And the skills folder holds no skill

  Scenario: oversized instructions are refused
    When the user creates the skill "huge" with instructions of 70000 characters
    Then the skill store refuses with "skills.too_large" and the parameters "limit=instructions, path=SKILL.md"
    And the skills folder holds no skill

  Scenario: two skills cannot share a name
    Given the user created the skill "weekly-review"
    When the user creates the skill "weekly-review" with the files:
      | path     | content |
      | notes.md | text    |
    Then the skill store refuses with "skills.duplicate" and the parameters "name=weekly-review"

  Scenario: the enabled state survives a restart
    Given the user created the skill "weekly-review"
    And the user created the skill "email-drafts"
    When the user disables the skill "weekly-review"
    And Kleia restarts
    Then the skills are:
      | name          | enabled | origin  |
      | email-drafts  | yes     | created |
      | weekly-review | no      | created |
    And the skill file "weekly-review/SKILL.md" does not contain "enabled"

  Scenario: a skill folder copied by hand is imported and disabled
    Given the user copies by hand the skill folder "inbox-zero" with:
      """
      ---
      name: inbox-zero
      description: Sort the inbox.
      ---
      Archive what is done.
      """
    Then the skills are:
      | name       | enabled | origin   |
      | inbox-zero | no      | imported |

  Scenario: a folder that breaks the format is not listed
    Given the user copies by hand the skill folder "broken" with:
      """
      no front matter
      """
    And the user created the skill "weekly-review"
    Then the skills are:
      | name          |
      | weekly-review |

  Scenario: edit a skill under a new name
    Given the user created the skill "weekly-review"
    And the user disables the skill "weekly-review"
    When the user replaces the skill "weekly-review" with:
      """
      ---
      name: friday-review
      description: The review of Friday.
      ---
      Start with the calendar.
      """
    Then the skill store succeeds
    And the skills are:
      | name          | description           | enabled | origin  |
      | friday-review | The review of Friday. | no      | created |

  Scenario: delete a skill
    Given the user created the skill "weekly-review"
    When the user deletes the skill "weekly-review"
    Then the skill store succeeds
    And the skills folder holds no skill

  Scenario: an unknown skill
    When the user enables the skill "nothing-here"
    Then the skill store refuses with "skills.not_found" and the parameters "name=nothing-here"
