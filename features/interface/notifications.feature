# language: en
@E7-8
Feature: Notification centre
  The backend notifies with a code and parameters, never text. A pending
  validation is in the centre until it is answered; a click on its native
  notification leads to the conversation.

  Scenario: a pending validation is notified until it is answered
    Given native notifications are enabled
    When a validation of "email.send" is requested in the conversation "c1"
    Then the centre lists a "validation.pending" notification for the conversation "c1"
    And the notification carries no text, only the parameter "tool" = "email.send"
    When the validation is answered
    Then the centre lists no notification

  Scenario: clicking the native notification opens the conversation
    Given native notifications are enabled
    When a validation of "email.send" is requested in the conversation "c1"
    And the interface shows its native notification
    And the user clicks the native notification
    Then the interface is told to open the conversation "c1"

  Scenario: native notifications can be turned off
    Given native notifications are disabled
    When a validation of "email.send" is requested in the conversation "c1"
    And the interface shows its native notification
    Then no native notification is shown

  Scenario: the budget alert is a code with amounts only
    Given native notifications are enabled
    When the monthly budget of 5 EUR is exceeded
    Then the centre lists a "budget.exceeded" notification with only amounts
