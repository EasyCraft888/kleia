# language: en
@E21-2
Feature: Backend gate while locked
  While Kleia is locked, every service bound to the window except the lock
  service refuses its calls with "lock.locked", before reading or writing
  anything: no conversation, no note, no setting, no tool. The lock service
  keeps answering, so that the window can show the unlock screen.

  The services are bound as the window binds them, on Wails' own binding
  layer, and called by method name with JSON arguments, as the runtime calls
  them. The lock is the lock of the domain, over a keychain double.

  Scenario: a locked app refuses a chat send
    Given the owner has set the passphrase "correct horse battery"
    And the owner has a conversation "c1" titled "Garden"
    And the chat and the lock services are bound to the window
    When the interface sends "Hello" in the conversation "c1" through the bindings
    Then the send is rejected with the error code "lock.locked"
    And the chat model received no request
    And the conversation "c1" still holds no message
    And the lock service still answers through the bindings that Kleia is locked
