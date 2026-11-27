# language: en
@E27-3
Feature: Constraints of a tool in a conversation
  The Permissions tab of the conversation panel lets the user give a tool
  constraints in the conversation: folders with the native folder picker,
  accounts from the configured ones, recipients for email.send, and the
  level outside them. The user's constraints are shown, and only values
  within them are offered: a conversation can only narrow them.

  Background:
    Given the conversation "c1"
    And the email accounts "perso" and "work"

  Scenario: narrow the folders of a tool within the user's
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/work"
    When I open the constraints of "files.create" in the Permissions tab
    Then the constraints show "Your permissions allow only: /work"
    When I choose the folder "/work/docs" in the native picker
    Then the constraints of "files.create" in "c1" are saved with the folders "/work/docs"

  Scenario: a folder outside the user's is not offered
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/work"
    When I open the constraints of "files.create" in the Permissions tab
    And I choose the folder "/tmp" in the native picker
    Then the message "This folder is outside the folders your permissions allow." is shown
    And no constraint is saved

  Scenario: cancelling the native picker changes nothing
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/work"
    When I open the constraints of "files.create" in the Permissions tab
    And I cancel the native folder picker
    Then no constraint is saved

  Scenario: a failure of the native picker is shown
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/work"
    And the native folder picker fails
    When I open the constraints of "files.create" in the Permissions tab
    And I open the native folder picker
    Then the error "Something went wrong. The details are in the logs." is shown

  Scenario: a folder is compared without case
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/Users/Me/Work"
    When I open the constraints of "files.create" in the Permissions tab
    And I choose the folder "/users/me/work/docs" in the native picker
    Then the constraints of "files.create" in "c1" are saved with the folders "/users/me/work/docs"

  Scenario: only the user's accounts are offered
    Given the tool "email.send" at "confirm", the user's rule allowing only the account "work"
    When I open the constraints of "email.send" in the Permissions tab
    Then the accounts offered are "work"
    When I add the recipient "ann@acme.com"
    Then the constraints of "email.send" in "c1" are saved with the recipients "ann@acme.com"

  Scenario: remove the constraints of a tool
    Given the tool "files.create" at "auto" inside the folder "/work"
    When I open the constraints of "files.create" in the Permissions tab
    And I remove "/work"
    Then the constraints of "files.create" in "c1" are removed

  Scenario: a forbidden tool, or one that declares nothing, takes no constraint
    Given the tool "files.delete" at "forbidden" and the tool "notes.read" at "auto"
    When I open the conversation panel on the tab "Permissions"
    Then "files.delete" offers no constraints
    And "notes.read" offers no constraints

  Scenario: a refusal of the backend is shown with its message
    Given the tool "files.create" at "auto", the user's rule allowing only the folder "/work"
    And the backend refuses the constraints with the code "settings.invalid_constraint" of the kind "folders"
    When I open the constraints of "files.create" in the Permissions tab
    And I choose the folder "/work/docs" in the native picker
    Then the error "The rule “files.create” has an invalid folder: give absolute folders (or ~/…)." is shown
