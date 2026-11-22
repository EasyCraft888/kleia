# language: en
@E5T-9 @E14-5
Feature: Help navigation
  The user guide is embedded in the application (ADR 0006): it is navigated
  through the table of contents and through links between pages, without ever
  leaving the application. It is shown in the interface language, with the
  English page when a page has no translation (ADR 0040).

  Scenario: open a page from the table of contents
    Given the help is open on the home page
    When I choose "Validating actions" in the table of contents
    Then the page "Validating actions" is displayed
    And "Validating actions" is the current page of the table of contents

  Scenario: follow a link to a section of another page
    Given the help is open on the home page
    When I click the link "Configuration"
    Then the page "Configuration" is displayed
    And the section "Model providers" is scrolled into view

  Scenario: the guide follows the interface language
    Given the help is rendered in French
    Then the home page is displayed in French

  Scenario: a page without translation is shown in English
    Given the French guide has no translation of the "validation" page
    Then the "validation" page of the French guide is the English one
