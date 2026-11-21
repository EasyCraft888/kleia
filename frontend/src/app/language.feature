# language: en
@E7-0
Feature: Interface language
  The interface is available in English (source) and French. It follows the
  system language unless the settings override it.

  Scenario: the interface follows the system language
    Given the system language is "fr-FR"
    And no language is set in the settings
    When the application starts
    Then the help contents are labelled "Sommaire de l'aide"

  Scenario: the settings override the system language
    Given the system language is "fr-FR"
    And the language "en" is set in the settings
    When the application starts
    Then the help contents are labelled "Help contents"

  Scenario: an unsupported system language falls back to English
    Given the system language is "de-DE"
    And no language is set in the settings
    When the application starts
    Then the help contents are labelled "Help contents"
