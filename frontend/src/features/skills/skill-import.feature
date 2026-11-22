# language: en
@E18-7
Feature: Import a skill from the interface
  "Import a skill" opens the native picker. Kleia reads the chosen folder
  or archive and the interface shows a review: the name, version and
  description, the instructions and the files, and a warning that the skill
  is added disabled and treated as external content. Nothing is written
  until the user confirms. A refusal is shown from its error code.

  Scenario: review then import
    Given the picked skill is "weekly-review" from "weekly.zip" with the instructions "List the tasks." and the files "SKILL.md, refs/a.md"
    And the user opened the skills
    When the user clicks "Import a skill"
    Then the review shows "weekly-review", "From weekly.zip", "List the tasks." and "refs/a.md"
    And the review warns that the skill is added disabled
    And nothing was imported yet
    When the user confirms with "Import"
    Then Kleia was asked to import the reviewed skill
    And the list shows the skill "weekly-review" from "Imported from weekly.zip on Nov 22, 2026"

  Scenario: cancelling the review discards it
    Given the picked skill is "weekly-review" from "weekly.zip" with the instructions "List the tasks." and the files "SKILL.md"
    And the user opened the skills
    When the user clicks "Import a skill"
    And the user confirms with "Cancel"
    Then nothing was imported yet
    And the reviewed skill was discarded

  Scenario: an invalid skill is refused with a clear message
    Given reading the picked skill fails with the code "skills.missing_manifest"
    And the user opened the skills
    When the user clicks "Import a skill"
    Then the error "This is not a skill: it has no SKILL.md file at its root." is shown
    And no review is shown
