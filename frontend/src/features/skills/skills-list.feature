# language: en
@E18-5
Feature: Skills list
  In Settings › Skills, the user sees their skills: the name, the
  description and the origin of each (created in Kleia, or imported from a
  file on a date). Each skill has a switch that enables or disables it, and
  a delete action after a confirmation; the state is saved by Kleia. With no
  skill, the section explains what a skill is.

  Scenario: the list shows the name, description and origin of each skill
    Given Kleia holds the skills
      | name          | description                       | enabled | origin   | source         | imported at          |
      | email-drafts  | Draft emails in the user's style. | yes     | imported | drafts.zip     | 2026-11-20T09:00:00Z |
      | weekly-review | Run the weekly review.            | no      | created  |                |                      |
    When the user opens the skills
    Then the skill "email-drafts" shows "Draft emails in the user's style." and "Imported from drafts.zip on Nov 20, 2026"
    And the skill "weekly-review" shows "Run the weekly review." and "Created"
    And the skill "email-drafts" is enabled
    And the skill "weekly-review" is disabled

  Scenario: the switch enables a skill through Kleia
    Given Kleia holds the skills
      | name          | description            | enabled | origin  | source | imported at |
      | weekly-review | Run the weekly review. | no      | created |        |             |
    And the user opened the skills
    When the user switches on the skill "weekly-review"
    Then Kleia was asked to enable the skill "weekly-review"
    And the skill "weekly-review" is enabled

  Scenario: deleting a skill asks for confirmation first
    Given Kleia holds the skills
      | name          | description            | enabled | origin  | source | imported at |
      | weekly-review | Run the weekly review. | yes     | created |        |             |
    And the user opened the skills
    When the user clicks delete on the skill "weekly-review"
    Then a confirmation "Delete this skill?" is shown
    And no skill is deleted yet
    When the user confirms with "Delete"
    Then Kleia was asked to delete the skill "weekly-review"
    And the section shows "No skills yet"

  Scenario Outline: without any skill, the section explains what a skill is
    Given Kleia holds no skill
    When the user opens the skills in "<language>"
    Then the section shows "<text>"

    Examples:
      | language | text                       |
      | en       | No skills yet              |
      | fr       | Aucun skill pour le moment |

  Scenario: a refusal is shown from its error code
    Given Kleia holds the skills
      | name          | description            | enabled | origin  | source | imported at |
      | weekly-review | Run the weekly review. | no      | created |        |             |
    And enabling the skill "weekly-review" fails with the code "skills.not_found"
    And the user opened the skills
    When the user switches on the skill "weekly-review"
    Then the error "The skill “weekly-review” no longer exists." is shown
