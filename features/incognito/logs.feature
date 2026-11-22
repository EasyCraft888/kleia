# language: en
@E15-4
Feature: Logs switch
  While incognito is on with the Logs switch in effect, the application writes
  no log: an error that reaches the Wails boundary, which is logged as usual
  outside incognito, leaves no record. With incognito off, or on with the Logs
  switch not in effect, logging is unchanged. The logger follows the change
  of incognito at runtime, without a restart, and the Logs switch is frozen
  at activation like the other two.

  Scenario: an error at the Wails boundary is logged outside incognito
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the application log is recorded
    When an unexpected error "disk exploded" reaches the Wails boundary
    Then the application log holds the error "disk exploded"

  Scenario: an error at the Wails boundary is not logged in incognito with the Logs switch in effect
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the application log is recorded
    And the user turned incognito on
    When an unexpected error "disk exploded" reaches the Wails boundary
    Then the application log is empty
    And the frontend still receives the code "internal" for it

  Scenario: an error at the Wails boundary is logged in incognito when the Logs switch is not in effect
    Given the app started with the settings:
      """yaml
      version: 1
      incognito:
        logs: false
      """
    And the application log is recorded
    And the user turned incognito on
    When an unexpected error "disk exploded" reaches the Wails boundary
    Then the application log holds the error "disk exploded"

  Scenario: the logger follows incognito being turned on and off without a restart
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the application log is recorded
    And the user turned incognito on
    And an unexpected error "first failure" reached the Wails boundary
    And the user turned incognito off
    When an unexpected error "second failure" reaches the Wails boundary
    Then the application log holds the error "second failure"
    And the application log does not hold the error "first failure"

  Scenario: the Logs switch is frozen while incognito is on
    Given the app started with the settings:
      """yaml
      version: 1
      """
    And the application log is recorded
    And the user turned incognito on
    And the user turned the Logs switch off in the settings
    When an unexpected error "disk exploded" reaches the Wails boundary
    Then the application log is empty
