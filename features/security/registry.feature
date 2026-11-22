# language: en
Feature: Tool registry
  The registry only accepts Commands built by the core. It offers the model
  the allowed tools and routes every call through the tool's Command.

  Background:
    Given the following rules:
      | pattern      | level     |
      | files.*      | auto      |
      | files.delete | confirm   |
      | email.send   | forbidden |
      | email.read   | auto      |
    And a read-only tool "files.read"
    And a side-effect tool "files.delete"
    And a side-effect tool "email.send"
    And a read-only tool "email.read" whose output is untrusted
    And a side-effect tool "notes.create"

  @E2-7
  Scenario: a tool name already registered is refused
    Then registering a second tool "files.read" is refused

  @E2-7
  Scenario: forbidden tools are never offered to the model
    Then the tools offered to the model are "email.read, files.delete, files.read, notes.create"

  @E2-7 @E2-8
  Scenario: a forbidden tool called anyway is refused
    When the model calls the tool "email.send" with {"to": "a@example.com"}
    Then the call ends with "forbidden"
    And no validation is requested
    And the tool "email.send" is not run
    And the journal records the call with the decision "forbidden" and the outcome "not run"

  @E2-7
  Scenario: an unknown tool is reported to the model
    When the model calls the tool "files.rename"
    Then the call ends with "unknown tool"

  @E2-8
  Scenario Outline: no registered tool runs outside its Command
    Given <state>
    And the user approves
    Then every registered tool follows its Command's sequence

    Examples:
      | state                               |
      | a loaded configuration              |
      | the conversation is already tainted |
