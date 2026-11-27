# language: en
@E27-5
Feature: Dedicated permissions of contaminated conversations in Settings › Permissions
  The tools the user trusts even in a contaminated conversation (ADR 0079)
  are listed apart from the rules. The user adds one by picking a tool, and
  revokes one directly, not only from an approval dialog.

  Scenario: the dedicated permissions are listed apart from the rules
    Given the settings trust "email.send" even when contaminated, only within "@work.test"
    When I open Settings › Permissions
    Then the section "Even when contaminated" lists "email.send" only within "@work.test"

  Scenario: add a dedicated permission by picking a tool
    Given the settings trust no tool even when contaminated
    When I open Settings › Permissions
    And I pick "files.write" and click "Add"
    Then the dedicated permissions saved are "files.write"

  Scenario: revoke a dedicated permission
    Given the settings trust "email.send" even when contaminated, only within "@work.test"
    When I open Settings › Permissions
    And I click "Revoke email.send"
    Then no dedicated permission is saved any more

  Scenario: the section is translated
    Given the settings trust no tool even when contaminated
    When I open Settings › Permissions in "fr"
    Then the section "Même contaminée" says "Aucun outil ne s’exécute sans demander dans les conversations contaminées."
