# language: en
@E5T-9
Feature: Application start
  Until the interface shell (E7), the help fills the window.

  Scenario: the application starts on the help
    Given the application has just started
    Then the main area is displayed
    And the help contents are displayed
    And the home page of the guide is open
