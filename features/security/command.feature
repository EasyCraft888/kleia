# language: en
Feature: Command and argument validation
  Every tool run goes through a Command built by the core. The arguments
  proposed by the model are checked against the tool's schema before any
  other step, and checked again if the user edits them.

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
    And the model receives a message containing "arguments modifiés par l'utilisateur"
    And the tool "files.write" is not run

  @E2-3
  Scenario: edited and valid arguments replace the model's
    Given the user approves, replacing the arguments with {"path": "b.md", "content": "fixed"}
    When the model calls the tool "files.write" with {"path": "a.md", "content": "x"}
    Then the call ends with "succeeded"
    And the tool "files.write" is run with {"path": "b.md", "content": "fixed"}
