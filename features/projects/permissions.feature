# language: en
Feature: Project permissions as a ceiling
  A project holds permission rules, with their constraints (ADR 0079), and
  its own "even when contaminated" permissions (ADR 0082). The level of a
  tool in a conversation of the project is the strictest of the user's
  rules, the project's and the conversation's own. A project's rules may
  only restrict the user's. The only way above a project's ceiling is the
  user granting "this project" from a permission request, which raises it
  for every conversation of the project.

  Background:
    Given the user's rules for projects are:
      | pattern    | level   |
      | files.*    | auto    |
      | email.send | confirm |
    And the project "Acme" exists

  @E30-3
  Scenario: the project's rule is a ceiling over its conversation's own rules
    Given the project "Acme" gives "files.write" the level "confirm"
    And the user starts a conversation in the project "Acme"
    When the model of the project conversation calls "files.write"
    Then the project conversation's call asks the user first
    And a conversation in no project still runs "files.write" without asking

  @E30-3
  Scenario: a tool the project forbids cannot be requested, and no dialog opens
    Given the project "Acme" gives "email.send" the level "forbidden"
    And the user starts a conversation in the project "Acme"
    When the model of the project conversation asks for "email.send" at the level "confirm"
    Then the project permission request is answered "forbidden"
    And no dialog was opened for the project conversation

  @E30-3
  Scenario: the project's rules may only restrict the user's
    When the user gives "email.send" the level "auto" on the page of the project "Acme"
    Then the project change is refused with the code "settings.above_ceiling"
    And the project "Acme" holds no rule

  @E30-3
  Scenario: a request within the project's ceiling offers this conversation and this project
    Given the user starts a conversation in the project "Acme"
    And the project conversation's own rules give "files.write" the level "confirm"
    And the user will grant the next permission request for this project
    When the model of the project conversation asks for "files.write" at the level "auto"
    Then the permission dialog offered "once, conversation, project"
    And the project permission request is answered "granted" for the scope "project"
    And the project "Acme" gives "files.write" the level "auto" in its rules

  @E30-3
  Scenario: above the project's ceiling, only "this project" saves it, for all its conversations
    Given the project "Acme" gives "files.write" the level "confirm"
    And the user starts a conversation in the project "Acme"
    And the user will grant the next permission request for this project
    When the model of the project conversation asks for "files.write" at the level "auto"
    Then the permission dialog offered "once, project"
    And the project permission request is answered "granted" for the scope "project"
    And another conversation of the project "Acme" now runs "files.write" without asking

  @E30-3
  Scenario: above the project's ceiling, a contaminated conversation is not offered the user's defaults
    Given the project "Acme" gives "files.write" the level "confirm"
    And the user starts a conversation in the project "Acme"
    When the model of the contaminated project conversation asks for "files.write" at the level "auto"
    Then the permission dialog offered "once, project"

  @E30-3
  Scenario: the project's "even when contaminated" permission covers its contaminated conversations
    Given the user trusts "files.write" even when contaminated on the page of the project "Acme"
    And the user starts a conversation in the project "Acme"
    When the model of the contaminated project conversation calls "files.write"
    Then the project conversation's call runs without asking, on the project's grant
