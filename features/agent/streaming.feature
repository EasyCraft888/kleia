# language: en
Feature: Agent event stream
  The interface follows the loop as it goes: the model's text, tool calls,
  validations and the end of the processing are emitted to it in the order
  they happen.

  Background:
    Given the following rules:
      | pattern      | level   |
      | email.*      | auto    |
      | files.delete | confirm |
    And a read-only tool "email.read" whose output is untrusted
    And a side-effect tool "files.delete"

  @E3-6
  Scenario: text, tool calls, validation and end are emitted in order
    Given the user approves
    And the model answers in turn:
      | turn | answer                            |
      | 1    | text "Let me look."               |
      | 1    | call email.read                   |
      | 1    | call files.delete {"path":"a.md"} |
      | 2    | text "It is"                      |
      | 2    | text " done."                     |
    When the user writes "Read my emails then delete a.md"
    Then the following events are emitted, in order:
      | event                | detail                   |
      | text                 | Let me look.             |
      | tool call            | email.read               |
      | call end             | email.read: succeeded    |
      | taint                |                          |
      | tool call            | files.delete             |
      | validation requested | files.delete             |
      | validation resolved  | approved                 |
      | call end             | files.delete: succeeded  |
      | text                 | It is                    |
      | text                 | done.                    |
      | end                  | success                  |

  @E3-6
  Scenario: a refusal then a model error are emitted, and the end reports the error
    Given the user refuses with the note "no"
    And the model answers in turn:
      | turn | answer                            |
      | 1    | call files.delete {"path":"a.md"} |
      | 2    | failure "connection lost"         |
    When the user writes "Delete a.md"
    Then the following events are emitted, in order:
      | event                | detail                  |
      | tool call            | files.delete            |
      | validation requested | files.delete            |
      | validation resolved  | rejected                |
      | call end             | files.delete: rejected  |
      | end                  | error                   |
    And the request stops with the message "connection lost"
