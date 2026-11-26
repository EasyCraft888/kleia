# language: en
@E38-15
Feature: The setup wizard at startup
  At startup the app asks the setup service whether the setup wizard
  opens: when no model is configured or a capability has no provider, and
  the user never went through it. The wizard then fills the central area,
  the side panel free for the user guide it points to. Once the user went
  through it, the app shows the chat. The settings reopen it. The services
  of these scenarios are fakes.

  Scenario: the wizard opens at startup when the setup lacks something
    Given the setup service says the setup is needed
    When the application starts
    Then the central area shows the setup wizard under the title "Set up Kleia"

  Scenario: the wizard does not open once everything is set or the user went through it
    Given the setup service says the setup is not needed
    When the application starts
    Then the setup wizard is not shown
    And the central area shows the conversation "New conversation"

  Scenario: going through the wizard returns to the chat
    Given the setup service says the setup is needed
    When the application starts
    And I click "Skip the setup" in the wizard
    Then the setup wizard is not shown
    And the central area shows the conversation "New conversation"

  Scenario: the settings reopen the wizard
    Given the setup service says the setup is not needed
    When the application starts
    And I open the settings and click "Open the setup wizard"
    Then the central area shows the setup wizard under the title "Set up Kleia"
