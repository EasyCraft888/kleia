# language: en
Feature: Command and argument validation
  Every tool run goes through a Command built by the core. The arguments
  proposed by the model are checked against the tool's schema before any
  other step, and checked again if the user edits them. A call the user
  approved beforehand in Kleia's own window (a native dialog) is not
  confirmed a second time; every other step still applies to it, and only
  Kleia, on the user's gesture, can make such a call, never the model.

  Background:
    Given a rule "files.*" at level "auto"
    And a rule "files.write" at level "confirm"
    And a read-only tool "files.read"
    And the tool "files.read" expects arguments matching the schema:
      """
      {
        "type": "object",
        "properties": {"path": {"type": "string"}},
        "required": ["path"],
        "additionalProperties": false
      }
      """
    And a side-effect tool "files.write"
    And the tool "files.write" expects arguments matching the schema:
      """
      {
        "type": "object",
        "properties": {"path": {"type": "string"}, "content": {"type": "string"}},
        "required": ["path", "content"],
        "additionalProperties": false
      }
      """

  @E2-2
  Scenario: an empty Command refuses to run
    Given a Command that was not built by the core
    When we try to run it
    Then it refuses to run
    And it cannot be registered in the registry

  @E2-2
  Scenario: an allowed tool runs through its Command
    When the model calls the tool "files.read" with {"path": "notes.md"}
    Then the call ends with "succeeded"
    And the steps run in order:
      | run of files.read |
      | journal           |

  @E2-3
  Scenario Outline: invalid arguments are rejected before any other step
    When the model calls the tool "<tool>" with <arguments>
    Then the call ends with "invalid arguments"
    And no validation is requested
    And the tool "<tool>" is not run
    And the journal records the call with the decision "none" and the outcome "not run"

    Examples:
      | tool        | arguments                         |
      | files.read  | {}                                |
      | files.read  | {"path": 42}                      |
      | files.read  | {"path": "a", "unexpected": true} |
      | files.write | {"path": "a"}                     |

  @E2-3
  Scenario: arguments edited by the user are validated again
    Given the user approves, replacing the arguments with {"path": "a.md"}
    When the model calls the tool "files.write" with {"path": "a.md", "content": "x"}
    Then a validation is requested because of the configuration
    And the call ends with "invalid arguments"
    And the model receives a message containing "arguments edited by the user"
    And the tool "files.write" is not run

  @E2-3
  Scenario: edited and valid arguments replace the model's
    Given the user approves, replacing the arguments with {"path": "b.md", "content": "fixed"}
    When the model calls the tool "files.write" with {"path": "a.md", "content": "x"}
    Then the call ends with "succeeded"
    And the tool "files.write" is run with {"path": "b.md", "content": "fixed"}

  @F1-9
  Scenario: a call the user approved beforehand in Kleia's own window runs without asking again
    When Kleia runs the tool "files.write" with {"path": "a.md", "content": "x"}, approved beforehand by the user in its own window
    Then the call ends with "succeeded"
    And no validation is requested
    And the steps run in order:
      | run of files.write |
      | journal            |
    And the journal records the call with the decision "approved" and the outcome "success"
    And the journal records the call to "files.write" as made by the user

  @F1-9
  Scenario: a call the user approved beforehand is still refused when the rules forbid it
    Given a rule "files.delete" at level "forbidden"
    And a side-effect tool "files.delete"
    When Kleia runs the tool "files.delete" with {"path": "a.md"}, approved beforehand by the user in its own window
    Then the call ends with "forbidden"
    And no validation is requested
    And the tool "files.delete" is not run
    And the journal records the call with the decision "forbidden" and the outcome "not run"
