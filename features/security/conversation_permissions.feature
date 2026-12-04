# language: en
Feature: Permissions of a conversation
  Each conversation works with its own copy of the user's permission rules
  (ADR 0069). It can only restrict them: for each tool, the level is the
  stricter of the user's rules and the conversation's. A tool the user
  forbids stays forbidden everywhere, a tool the conversation forbids is
  forbidden there only and is not offered to its model. The taint rule and
  the once-only tools work as before.

  Background:
    Given a rule "notes.*" at level "auto"
    And a rule "email.send" at level "forbidden"
    And a side-effect tool "notes.create"
    And a side-effect tool "notes.delete"
    And a side-effect tool "email.send"

  @E26-3
  Scenario: a conversation forbids a tool the user allows, and only there
    Given a conversation "locked" whose rules the user saved as:
      | pattern      | level     |
      | notes.*      | auto      |
      | notes.delete | forbidden |
    And a conversation "open" with a copy of the user's rules
    When the model of "locked" calls the tool "notes.delete"
    Then the call ends with "forbidden"
    And the tool "notes.delete" is not run
    When the model of "open" calls the tool "notes.delete"
    Then the call ends with "succeeded"
    And no validation is requested

  @E26-3
  Scenario: a tool the user forbids stays forbidden, whatever the conversation's copy says
    Given a conversation "edited" whose stored rules were changed behind the save check to:
      | pattern    | level |
      | email.send | auto  |
      | *          | auto  |
    When the model of "edited" calls the tool "email.send"
    Then the call ends with "forbidden"
    And no validation is requested
    And the model of "edited" is not offered the tool "email.send"

  @E26-3
  Scenario: saving a rule looser than the user's is refused
    Given a conversation "c" with a copy of the user's rules
    When the user saves the rules of "c" as:
      | pattern | level |
      | notes.* | auto  |
      | email.* | auto  |
    Then the save is refused with the code "settings.above_ceiling" for the pattern "email.*" and the tool "email.send"
    And the rules of "c" are still a copy of the user's rules

  @E26-3
  Scenario: the model is not offered a tool forbidden in its conversation
    Given a conversation "locked" whose rules the user saved as:
      | pattern      | level     |
      | notes.*      | auto      |
      | notes.delete | forbidden |
    And a conversation "open" with a copy of the user's rules
    Then the model of "locked" is not offered the tool "notes.delete"
    And the model of "locked" is offered the tool "notes.create"
    And the model of "open" is offered the tool "notes.delete"

  @E26-3
  Scenario: in a tainted conversation with its own rules, an automatic side effect still asks
    Given a conversation "c" with a copy of the user's rules
    And the conversation is already tainted
    When the model of "c" calls the tool "notes.create"
    Then a validation is requested because of the taint

  @E26-3
  Scenario: a once-only tool offers "once" only in a conversation with its own rules
    Given a rule "mail.send" at level "confirm"
    And a side-effect tool "mail.send" that allows "once" approvals only
    And a conversation "c" with a copy of the user's rules
    And the user approves for the session
    When the model of "c" calls the tool "mail.send"
    Then the validation offers only the scope "once"
    When the model of "c" calls the tool "mail.send"
    Then 2 validations have been requested

  @E26-3
  Scenario: a built-in automatic tool stays automatic in a conversation with its own rules
    Given a read-only tool "core.ask_user"
    And the built-in defaults make "core.ask_user" automatic
    And a conversation "c" whose rules the user saved as:
      | pattern | level   |
      | notes.* | confirm |
    When the model of "c" calls the tool "core.ask_user"
    Then the call ends with "succeeded"
    And no validation is requested

  @E26-3
  Scenario: tightening the user's rules applies at once to a conversation's copy
    Given a conversation "c" with a copy of the user's rules
    When the user changes their rule "notes.*" to the level "confirm"
    And the model of "c" calls the tool "notes.create"
    Then a validation is requested because of the configuration

  @E26-3
  Scenario: saving a conversation's rules forgets its session approvals only
    Given a rule "calendar.*" at level "confirm"
    And a side-effect tool "calendar.add"
    And a conversation "a" with a copy of the user's rules
    And a conversation "b" with a copy of the user's rules
    And the user approves for the session
    And the model of "a" has called the tool "calendar.add"
    And the model of "b" has called the tool "calendar.add"
    When the user saves the rules of "a" as:
      | pattern    | level   |
      | notes.*    | auto    |
      | calendar.* | confirm |
    And the model of "a" calls the tool "calendar.add"
    And the model of "b" calls the tool "calendar.add"
    Then 3 validations have been requested

  @E26-3
  Scenario: a conversation whose rules cannot be read refuses the call
    Given a conversation "c" with a copy of the user's rules
    And the rules of the conversations cannot be read
    When the model of "c" calls the tool "notes.create"
    Then the call ends with "forbidden" with the code "command.conversation_settings_unavailable"
    And the tool "notes.create" is not run
    And the journal records the call with the decision "forbidden" and the outcome "not run"

  @F1-7
  Scenario: approvals given for the session are not carried into a fork
    Given a rule "calendar.*" at level "confirm"
    And a side-effect tool "calendar.add"
    And a conversation "a" with a copy of the user's rules
    And the user approves for the session
    And the model of "a" has called the tool "calendar.add"
    And conversation "b" is a fork of "a"
    When the model of "b" calls the tool "calendar.add"
    Then 2 validations have been requested
