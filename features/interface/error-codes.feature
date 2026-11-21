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
