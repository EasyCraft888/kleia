# language: en
Feature: Permission requests
  The model never changes a permission: it may ask for one with the core
  tool permissions.request (ADR 0079), naming a tool, a level, optional
  constraints and its reason. The user answers in a dialog: once (the next
  call of the tool only), for this conversation (the rule is saved in the
  conversation's settings), or refuse. A request above the user's own rules
  cannot be granted for the conversation. Some requests are answered
  without a dialog. The model reads the outcome as a structured result.

  Background:
    Given the following rules:
      | pattern      | level     |
      | files.*      | auto      |
      | notes.create | confirm   |
      | email.send   | forbidden |
      | mail.send    | confirm   |
    And a side-effect tool "files.write"
    And a side-effect tool "files.delete"
    And a side-effect tool "notes.create"
    And a side-effect tool "email.send"
    And a side-effect tool "mail.send" that allows "once" approvals only
    And the tool "files.write" tells the folder of its path
    And the core tool permissions.request
    And a conversation "c" whose rules the user saved as:
      | pattern      | level   |
      | files.*      | auto    |
      | files.write  | confirm |
      | files.delete | confirm |
      | notes.create | confirm |
      | mail.send    | confirm |

  @E27-4
  Scenario: the request is a core tool the model is offered, and its call needs no approval of its own
    Then the model of "c" is offered the tool "permissions.request"
    When the user refuses
    And the model of "c" asks for the level "auto" on "files.write" because "I need to save the report"
    Then 1 validations have been requested
    And the permission dialog shows "files.write" at the level "auto" with the reason "I need to save the report"

  @E27-4
  Scenario: the user can forbid the request tool like any tool
    Given the user adds the rule "permissions.request" at level "forbidden" to their rules
    Then the model of "c" is not offered the tool "permissions.request"
    When the model of "c" asks for the level "auto" on "files.write" because "I need to save the report"
    Then the call ends with "forbidden"
    And no validation is requested

  @E27-4
  Scenario: granted for this conversation, the rule is saved with its constraints in the conversation's settings
    Given the user approves for this conversation
    When the model of "c" asks for the level "auto" on "files.write" inside the folder "/home/me/Projects" because "I write the report there"
    Then the validation offers the scopes "once" and "conversation"
    And the permission dialog shows the folder "/home/me/Projects"
    And the permission request is answered "granted" for the scope "conversation"
    And the rules of "c" give "files.write" the level "auto" inside the folder "/home/me/Projects"
    When the model of "c" writes the file "/home/me/Projects/report.md" with the tool "files.write"
    Then the call ends with "succeeded"
    And 1 validations have been requested
    When the model of "c" writes the file "/home/me/Other/report.md" with the tool "files.write"
    Then 2 validations have been requested
    And a validation is requested because of the constraints

  @E27-4
  Scenario: granted once, only the next call of the tool runs without asking
    Given the user approves once
    When the model of "c" asks for the level "auto" on "files.write" because "a single file to write"
    Then the permission request is answered "granted" for the scope "once"
    And the model receives a message containing "granted (once)"
    When the model of "c" calls the tool "files.write"
    Then the call ends with "succeeded"
    And 1 validations have been requested
    When the model of "c" calls the tool "files.write"
    Then 2 validations have been requested
    And the rules of "c" give "files.write" the level "confirm"

  @E27-4
  Scenario: granted once inside a folder, a call outside it neither uses nor spends the grant
    Given the user approves once
    When the model of "c" asks for the level "auto" on "files.write" inside the folder "/home/me/Projects/" because "one report to write"
    Then the permission dialog shows the folder "/home/me/Projects"
    When the model of "c" writes the file "/home/me/Other/report.md" with the tool "files.write"
    Then 2 validations have been requested
    When the model of "c" writes the file "/home/me/Projects/report.md" with the tool "files.write"
    Then the call ends with "succeeded"
    And 2 validations have been requested

  @E27-4
  Scenario: a constraint the tool cannot be bounded by is refused
    When the model of "c" asks for the level "auto" on "files.delete" inside the folder "/home/me/Projects" because "cleaning up"
    Then the call ends with "invalid arguments"
    And no validation is requested

  @E27-4
  Scenario: a request above the user's rules can be granted once only
    Given the user approves for this conversation
    When the model of "c" asks for the level "auto" on "notes.create" because "many notes to take"
    Then the validation offers only the scope "once"
    And the permission dialog says the request is above the user's rules
    And the permission request is answered "granted" for the scope "once"
    And the rules of "c" give "notes.create" the level "confirm"

  @E27-4
  Scenario: refusing returns a refusal to the model, with the user's note
    Given the user refuses with the note "not in this folder"
    When the model of "c" asks for the level "auto" on "files.write" because "I need to save the report"
    Then the permission request is answered "refused" with the note "not in this folder"
    When the model of "c" calls the tool "files.write"
    Then the call ends with "rejected"
    And 2 validations have been requested

  @E27-4
  Scenario Outline: some requests are answered without a dialog
    When the model of "c" asks for the level "<level>" on "<tool>" because "the task needs it"
    Then the permission request is answered "<status>"
    And no validation is requested

    Examples:
      | tool         | level   | status          |
      | nothing.here | auto    | unknown_tool    |
      | email.send   | auto    | forbidden       |
      | mail.send    | auto    | once_only       |
      | files.write  | confirm | already_allowed |

  @E27-4
  Scenario: a permission that could not be saved is not granted
    Given the conversations' settings cannot be saved
    And the user approves for this conversation
    When the model of "c" asks for the level "auto" on "files.write" because "I need to save the report"
    Then the call ends with "failed" with the code "command.grant_unsaved"
    And the rules of "c" give "files.write" the level "confirm"

  @E27-4
  Scenario: saving a granted rule keeps the conversation's session approvals
    Given the user approves for the session
    And the model of "c" has called the tool "files.delete"
    And the user approves for this conversation
    When the model of "c" asks for the level "auto" on "files.write" because "I need to save the report"
    And the model of "c" calls the tool "files.delete"
    Then the call ends with "succeeded"
    And 2 validations have been requested
