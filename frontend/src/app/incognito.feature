# language: en
@E15-6
Feature: Incognito control and indicator
  The user turns incognito on and off from the conversation header and always
  knows when it is on. Turning it on or off starts a new conversation: the
  interface shows the one the backend opened. The indicator lists the switches
  frozen at activation (ADR 0036); settings edited meanwhile change nothing
  until the next activation.

  Scenario: turning incognito on shows the indicator and a new conversation
    Given the conversation "Budget Q1" is open with the message "What is the Q1 budget?"
    When I turn incognito on
    Then the incognito indicator is shown
    And the window chrome is marked as incognito
    And the incognito control is pressed and says that a new conversation starts
    And the conversation opened by the backend is shown
    And the message "What is the Q1 budget?" is no longer shown
    And "Budget Q1" is no longer the active conversation

  Scenario: turning incognito off removes the indicator and starts a new conversation
    Given incognito is on and its conversation holds the message "Draft of a private mail"
    When I turn incognito off
    Then no incognito indicator is shown
    And the window chrome is no longer marked as incognito
    And the incognito control is not pressed
    And the conversation opened by the backend is shown
    And the message "Draft of a private mail" is no longer shown
    And the incognito announcement reads "Incognito is off. A new conversation started."

  Scenario: the change is announced politely
    Given the application has started
    When I turn incognito on
    Then the incognito announcement is polite and reads "Incognito is on. A new conversation started."

  Scenario: the indicator lists the switches frozen at activation, on every screen
    Given incognito is on with the switches "Audit log" and "Logs" in effect
    And I have opened the Incognito section of the settings
    When I turn on the setting "History"
    Then the incognito settings are saved with History on
    And the incognito indicator is shown
    And the incognito indicator lists "Audit log" and "Logs" only

  Scenario: the control, the indicator and the announcement are translated
    Given the application has started in "fr"
    When I turn incognito on
    Then the control "Mode incognito" is pressed
    And the indicator "Indicateur du mode incognito" lists "Journal d’audit", "Historique" and "Journaux"
    And the incognito announcement reads "Incognito activé. Une nouvelle conversation a démarré."
