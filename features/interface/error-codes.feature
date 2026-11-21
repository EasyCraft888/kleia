# language: en
@E7-12
Feature: Error codes at the Wails boundary
  The backend never sends human text to the interface: an error that crosses
  the Wails boundary is a stable code of the catalogue with its parameters.
  The frontend maps the code to a locale key.

  Scenario: an agent error reaches the interface as a code with its parameters
    Given the model asks for "files.read" at every turn, never concluding
    And the turn limit is 3
    When the user sends "loop"
    Then the interface receives the error code "agent.turn_limit"
    And the error parameter "max" is "3"

  Scenario: a model failure reaches the interface as a code
    Given the model fails with "upstream 503: overloaded"
    When the user sends "hello"
    Then the interface receives the error code "model.failed"
    And the event sent to the interface does not contain "overloaded"

  Scenario: an unexpected error is sent as a generic code
    When a call fails with the unexpected error "disk is full at /Users/me"
    Then the call is rejected with the error code "internal"
    And the message sent to the interface does not contain "disk is full"

  Scenario: every code of the catalogue is translated
    Then every code of the catalogue has an "en" and a "fr" translation

  @E7-4
  Scenario: a failed tool reaches the interface as a code, not as its text
    Given the tool "files.read" fails with "disk full at /Users/me"
    And the model calls "files.read" then answers "Sorry."
    When the user sends "read my file"
    Then the tool block receives the error code "tool.failed"
    And the event sent to the interface does not contain "disk full"

  @E7-4
  Scenario: a successful tool sends its result to the tool block
    Given the tool "tasks.list" returns "4 tasks"
    And the model calls "tasks.list" then answers "Done."
    When the user sends "list"
    Then the tool block receives the result "4 tasks" in 0 ms or more
