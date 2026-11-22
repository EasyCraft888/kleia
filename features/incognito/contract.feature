# language: en
@E15-1
Feature: Incognito contract
  Incognito mode is a configuration of three independent switches, Audit log,
  History and Logs, each meaning "incognito disables this". They are stored in
  the settings under incognito: {audit_log, history, logs} and each is true
  when the section or the key is missing. A separate on/off control activates
  the mode.

  Activation lives in memory only: the app always starts with incognito off,
  and turning it on or off leaves no trace, not in the journal, not in the
  settings file, nowhere. The switches in effect are read from the settings
  when incognito is turned on and stay frozen until it is turned off.

  Scenario: the switches all disable their layer when the settings have no incognito section
    Given the user's settings file contains:
      """yaml
      version: 1
      allowed_folders:
        - Documents
      """
    When the app starts
    Then the Audit log, History and Logs switches are all enabled in the settings

  Scenario: a missing key defaults to enabled and a given key is honoured
    Given the user's settings file contains:
      """yaml
      version: 1
      incognito:
        history: false
      """
    When the app starts
    Then the History switch is disabled in the settings
    And the Audit log and Logs switches are enabled in the settings

  Scenario: incognito is off after a restart
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the user turned incognito on
    When the app restarts
    Then incognito is off

  Scenario: the switches in effect are frozen while incognito is on
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the user turned incognito on
    When the user turns the Logs switch off in the settings
    Then incognito is on with the Audit log, History and Logs switches all in effect

  Scenario: a new activation reads the switches again
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the user turned incognito on
    And the user turned the Logs switch off in the settings
    And the user turned incognito off
    When the user turns incognito on
    Then incognito is on with the Audit log and History switches in effect and the Logs switch not in effect

  Scenario: turning incognito on and off leaves no trace
    Given the app started with the settings:
      """yaml
      version: 1
      incognito:
        logs: false
      """
    And the journal is empty
    And a snapshot of everything the app stored
    When the user turns incognito on and then off
    Then the journal is still empty
    And nothing the app stored has changed, the settings file included
