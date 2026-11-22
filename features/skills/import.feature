# language: en
@E18-7
Feature: Import a skill
  The user imports a skill written elsewhere, from a folder or a zip
  archive chosen with the native picker. Before anything is written, a
  review shows its manifest, its instructions and the list of its files.
  An imported skill is added disabled, with its origin: the file it came
  from and the date of the import. An invalid or oversized skill is
  refused with its error code, and nothing is written. The clock of these
  scenarios reads 2026-11-22T10:00:00Z.

  Scenario: review then import an archive
    Given the user picks the archive "weekly.zip" holding:
      | path                     | content                                                                              |
      | weekly-review/SKILL.md   | ---\nname: weekly-review\ndescription: Run the weekly review.\nversion: 2\n---\nList the tasks. |
      | weekly-review/refs/a.md  | # Template                                                                           |
    When the user reviews the skill to import
    Then the review shows the skill "weekly-review" described "Run the weekly review." with the files "SKILL.md, refs/a.md"
    And the review shows the instructions "List the tasks."
    And the skills folder holds no skill
    When the user confirms the import
    Then the skills are:
      | name          | enabled | origin   | source     |
      | weekly-review | no      | imported | weekly.zip |
    And the skill "weekly-review" was imported on "2026-11-22T10:00:00Z"

  Scenario: import a folder
    Given the user picks the folder "inbox" holding:
      | path     | content                                                    |
      | SKILL.md | ---\nname: inbox-zero\ndescription: Sort the inbox.\n---\nArchive. |
    When the user reviews the skill to import
    And the user confirms the import
    Then the skills are:
      | name       | enabled | origin   | source |
      | inbox-zero | no      | imported | inbox  |

  Scenario Outline: an invalid skill is refused and nothing is written
    Given the user picks the archive "bad.zip" holding:
      | path   | content   |
      | <path> | <content> |
    When the user reviews the skill to import
    Then the import is refused with "<code>" and the parameters "<params>"
    And the skills folder holds no skill

    Examples:
      | path           | content                                         | code                    | params                |
      | notes.md       | text                                            | skills.missing_manifest |                       |
      | SKILL.md       | ---\nname: Bad Name\ndescription: d\n---\nx      | skills.invalid_name     | name=Bad Name         |
      | SKILL.md       | ---\nname: a\ndescription: d\n---\n{70000 x}     | skills.too_large        | limit=instructions, path=SKILL.md |

  Scenario: a skill whose name is taken is refused
    Given the user created the skill "weekly-review"
    And the user picks the folder "copy" holding:
      | path     | content                                                       |
      | SKILL.md | ---\nname: weekly-review\ndescription: Again.\n---\nx |
    When the user reviews the skill to import
    Then the import is refused with "skills.duplicate" and the parameters "name=weekly-review"

  Scenario: cancelling the picker imports nothing
    Given the user cancels the picker
    When the user reviews the skill to import
    Then there is nothing to review
    And the skills folder holds no skill
