# language: en
Feature: External changes to the configuration
  The configuration file can be changed outside the application, by the user
  or by another program. Such a change is never applied silently: the
  approved version stays in force, and the differences are shown to the
  user, who decides.

  Background:
    Given an approved configuration file containing:
      """yaml
      version: 1
      permissions:
        - pattern: files.delete
          level: confirm
      """

  @E5-4
  Scenario: a change while the application runs is detected without being applied
    Given the application watches the configuration
    When another program replaces "level: confirm" with "level: auto" in the configuration file
    Then the change is reported as external
    And the differences show the removed line "level: confirm" and the added line "level: auto"
    And the configuration in force still sets "files.delete" to "confirm"

  @E5-4
  Scenario: a change made while the application was closed is detected at start-up without being applied
    When another program replaces "level: confirm" with "level: auto" in the configuration file
    And the application loads the configuration
    Then the change is reported as external
    And the differences show the removed line "level: confirm" and the added line "level: auto"
    And the configuration in force still sets "files.delete" to "confirm"

  @E5-4
  Scenario: an invalid external change is reported with its problems
    Given the application watches the configuration
    When another program replaces "level: confirm" with "level: always" in the configuration file
    Then the change is reported as external
    And the change cannot be applied because "niveau invalide"
    And the configuration in force still sets "files.delete" to "confirm"

  # The confirmation window comes with E7-9.
  @E5-4 @wip
  Scenario: the user accepts the change in the confirmation window
    Given the application watches the configuration
    When another program replaces "level: confirm" with "level: auto" in the configuration file
    Then a confirmation window shows the differences
    When the user accepts the change in the confirmation window
    Then the configuration in force sets "files.delete" to "auto"

  @E5-4 @wip
  Scenario: the user rejects the change in the confirmation window
    Given the application watches the configuration
    When another program replaces "level: confirm" with "level: auto" in the configuration file
    Then a confirmation window shows the differences
    When the user rejects the change in the confirmation window
    Then the configuration file goes back to the approved version
    And the configuration in force still sets "files.delete" to "confirm"
