# language: en
@E27-3
Feature: Constraints of a permission rule
  In Settings › Permissions a rule may carry constraints: the folders a
  files tool may touch (chosen with the native folder picker), the email
  accounts an email tool may use (from the configured accounts), the
  recipients email.send may write to, and whether a call outside them asks
  or is forbidden. Only the kinds the rule's registered tools declare are
  offered; a forbidden rule takes none.

  Background:
    Given the email accounts "perso" and "work"

  Scenario: add a folder with the native picker, then forbid outside it
    Given the rule "files.*" set to "auto"
    When I open the constraints of "files.*"
    Then the constraints offer "Folders" only
    When I choose the folder "/Users/me/Projects" in the native picker
    Then the rule "files.*" is saved with the folders "/Users/me/Projects" and outside "confirm"
    And the constraints of "files.*" are counted as "1 constraint"
    When I set outside the constraints to "Forbidden"
    Then the rule "files.*" is now saved with the folders "/Users/me/Projects" and outside "forbidden"

  Scenario: cancelling the native picker changes nothing
    Given the rule "files.*" set to "auto"
    When I open the constraints of "files.*"
    And I cancel the native folder picker
    Then no permission is saved

  Scenario: a failure of the native picker is shown
    Given the rule "files.*" set to "auto"
    And the native folder picker fails
    When I open the constraints of "files.*"
    And I open the native folder picker
    Then the error "Something went wrong. The details are in the logs." is shown

  Scenario: choose an account and add recipients for email.send
    Given the rule "email.send" set to "confirm"
    When I open the constraints of "email.send"
    Then the constraints offer "Email accounts" and "Recipients"
    When I check the account "work"
    Then the rule "email.send" is saved with the accounts "work"
    When I add the recipient "@acme.com"
    Then the rule "email.send" is saved with the accounts "work" and the recipients "@acme.com"
    When I add the recipient "@ACME.com" again
    Then nothing more is saved
    When I try to add the recipient "bob"
    Then the message "Give an address (name@example.com) or a domain (@example.com)." is shown

  Scenario: fast edits build on each other before the settings reload
    Given the rule "email.send" set to "confirm"
    And the settings reload late
    When I open the constraints of "email.send"
    And I check the accounts "perso" then "work"
    Then the rule "email.send" is saved with the accounts "perso" and "work"

  Scenario: an Ask rule can only forbid outside its constraints
    Given the rule "files.*" set to "confirm" inside the folder "/Users/me/Projects"
    When I open the constraints of "files.*"
    Then outside the constraints only "Forbidden" is offered
    And the editor says "This rule already asks: outside its constraints, an action can only be forbidden."

  Scenario: a rule over several kinds of tools warns about the others
    Given the rule "*" set to "confirm"
    When I open the constraints of "*"
    Then the constraints offer "Folders", "Email accounts" and "Recipients"
    And the editor says "Some tools of this rule cannot be bounded by every kind below: what they touch stays unbounded."

  Scenario: remove the last constraint
    Given the rule "files.*" set to "auto" inside the folder "/Users/me/Projects"
    When I open the constraints of "files.*"
    And I remove "/Users/me/Projects"
    Then the rule "files.*" is saved without constraints

  Scenario: a forbidden rule takes no constraint
    Given the rule "files.*" set to "auto" inside the folder "/Users/me/Projects"
    When I set "files.*" to "Forbidden"
    Then the rule "files.*" is saved without constraints
    And the rule "files.*" offers no constraints

  Scenario: a rule whose tools declare nothing offers no constraints
    Given the rule "tasks.*" set to "auto"
    Then the rule "tasks.*" offers no constraints

  Scenario: invalid constraints are refused with their message
    Given the rule "files.*" set to "auto"
    And the backend refuses the constraints with the code "settings.invalid_constraint" of the kind "folders"
    When I open the constraints of "files.*"
    And I choose the folder "relative" in the native picker
    Then the error "The rule “files.*” has an invalid folder: give absolute folders (or ~/…)." is shown
