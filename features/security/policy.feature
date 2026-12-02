# language: en
Feature: Validation policy
  Only the user sets, in their configuration, the validation level of each
  tool: auto, confirm or forbidden. A rule targets a specific tool or a
  pattern; the most specific one wins.

  @E2-4
  Scenario Outline: the most specific rule wins
    Given the following rules:
      | pattern           | level     |
      | *                 | forbidden |
      | files.*           | auto      |
      | files.delete      | confirm   |
      | docker.images.*   | auto      |
      | docker.*          | confirm   |
    Then the level of "<tool>" is "<level>", set by the rule "<rule>"

    Examples:
      | tool                 | level     | rule            |
      | files.read           | auto      | files.*         |
      | files.delete         | confirm   | files.delete    |
      | docker.images.list   | auto      | docker.images.* |
      | docker.prune         | confirm   | docker.*        |
      | email.send           | forbidden | *               |

  @E2-4
  Scenario: a tool without a rule is "confirm"
    Given a configuration without any rule
    Then the level of "notes.create" is "confirm", with no rule applied

  @E2-4
  Scenario: a tool without a rule asks for a validation before running
    Given a configuration without any rule
    And a side-effect tool "notes.create"
    And the user approves
    When the model calls the tool "notes.create"
    Then a validation is requested because of the configuration
    And the steps run in order:
      | validation          |
      | run of notes.create |
      | journal             |

  @E2-4
  Scenario: a tool cannot set any level
    Then a tool's contract does not allow declaring a validation level

  @E2-4
  Scenario: an MCP server's tool follows the user's rule
    Given a rule "docker.*" at level "confirm"
    And a side-effect tool "docker.prune"
    And the user refuses with the note "not now"
    When the model calls the tool "docker.prune"
    Then a validation is requested because of the configuration
    And the call ends with "rejected"
    And the model receives a message containing "not now"
    And the tool "docker.prune" is not run
