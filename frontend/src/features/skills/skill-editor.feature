# language: en
@E18-6
Feature: Create and edit a skill
  In Settings › Skills, "Create a skill" opens a form: name, description,
  version, instructions on several lines, and resource files. "Edit" opens
  the same form filled with the skill. Kleia checks the skill when it is
  saved; a refusal is shown next to the field it is about, from its error
  code. A saved skill appears in the list.

  Scenario: create a skill with a resource file
    Given Kleia holds no skill
    And the user opened the skills
    When the user clicks "Create a skill"
    And the user fills the name "weekly-review", the description "Run the weekly review." and the instructions:
      """
      List the open tasks.
      Then the notes of the week.
      """
    And the user adds the file "template.md" reading "# Week {n}"
    And the user saves the skill
    Then Kleia was asked to create the skill "weekly-review" with those instructions and the files "template.md"
    And the list shows the skill "weekly-review"

  Scenario: edit a skill
    Given Kleia holds the skill "weekly-review" described "Run the weekly review." with the instructions "List the tasks." and the file "template.md"
    And the user opened the skills
    When the user clicks "Edit the skill weekly-review"
    Then the form shows the description "Run the weekly review." and the instructions "List the tasks."
    When the user replaces the description with "The Friday review."
    And the user saves the skill
    Then Kleia was asked to replace the skill "weekly-review" with the description "The Friday review." and the files "template.md"

  Scenario: a refusal is shown next to its field
    Given Kleia holds no skill
    And saving a skill fails with the code "skills.invalid_manifest" for the field "description"
    And the user opened the skills
    When the user clicks "Create a skill"
    And the user fills the name "weekly-review", the description "" and the instructions:
      """
      Do it.
      """
    And the user saves the skill
    Then the error "The skill is invalid: check its description." is shown under the field "Description"
    And the form is still open
