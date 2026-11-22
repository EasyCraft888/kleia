# language: en
@E7-15
Feature: Coded errors through every bound service
  A call of the interface that the backend refuses reaches the screen with
  its own code: through Wails' binding layer, every bound service rejects
  the call with the error payload (code, params, fields), as the frontend
  reads it, in the desktop and the server-mode build alike. The interface
  then shows the refusal's own message, not "Something went wrong".

  Scenario: every bound service rejects a failed call with the error payload
    When the interface calls every bound service with an argument it cannot read
    Then every bound service rejects the call with the error payload code "internal"

  Scenario: saving a note changed on disk meanwhile is rejected as a conflict
    Given the note "n1" was changed on disk since the editor loaded it
    When the interface saves the note "n1" through the bindings
    Then the bindings reject the call with the error code "notes.conflict"
    And the rejection has the parameter "id" set to "n1"

  Scenario: saving a skill without a description is rejected on the description field
    When the interface saves a new skill "brief" without a description through the bindings
    Then the bindings reject the call with the error code "skills.invalid_manifest"
    And the rejection has the parameter "field" set to "description"

  Scenario: opening the inbox with no account is rejected as no account
    Given no email account is configured for the bindings
    When the interface opens the inbox through the bindings
    Then the bindings reject the call with the error code "email.no_account"

  Scenario: a dictation without local transcription is rejected as unavailable
    Given local transcription is not available to the bindings
    When the interface transcribes a recording through the bindings
    Then the bindings reject the call with the error code "transcription.unavailable"

  Scenario: an unexpected error is rejected with the generic code, without its text
    Given the notes folder cannot be read by the bindings
    When the interface lists the notes through the bindings
    Then the bindings reject the call with the error code "internal"
    And the rejection sent to the interface does not contain the notes folder
