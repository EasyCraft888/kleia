# language: en
@E7-8
Feature: Notifications
  The bell counts the pending validations and opens the notification centre.
  In the background, a native notification tells that an action waits,
  without any sensitive content; clicking it leads to the conversation.

  Background:
    Given a validation of "email.send" pending in the conversation "c1"
    And a budget alert of 16.00 EUR spent out of 20.00 EUR

  Scenario: the bell counts the pending validations
    When the sidebar bell is shown
    Then the bell is labelled "Notifications, 1 validation pending"

  Scenario: the centre lists the notifications with their action
    When I open the notification centre
    Then the notification "Validation required" offers "Review"
    And the notification "Monthly budget exceeded" reads "€16.00 of €20.00" and offers "View costs"

  Scenario: filter the validations
    When I open the notification centre
    And I choose the filter "Validations · 1"
    Then only the notification "Validation required" is listed

  Scenario: reviewing a validation leads to its conversation
    When I open the notification centre
    And I click "Review"
    Then the conversation "c1" is opened

  Scenario: mark all as read
    When I open the notification centre
    And I click "Mark all as read"
    Then every notification is marked as read

  Scenario: a validation in the background raises a native notification without sensitive content
    Given the window is in the background
    When a new validation of "email.send" arrives
    Then a native notification "Validation required" says "An action is waiting for your validation."
    And the native notification does not mention "email.send"

  Scenario: clicking the native notification leads to the conversation
    When the native notification of the validation is clicked
    Then the conversation "c1" is opened

  Scenario: the centre is translated
    When I open the notification centre in "fr"
    Then the notification "Budget mensuel dépassé" reads "16,00 € sur 20,00 €" and offers "Voir les coûts"
