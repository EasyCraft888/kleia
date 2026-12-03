# language: en
@F7-10
Feature: The default presentation template in the settings
  The section "Allowed folders" shows, next to the artifacts folder, the
  user's default presentation template. "Choose…" opens the native file
  dialog, filtered to .pptx and .potx, and saves the file chosen; a cancelled
  dialog saves nothing. "Clear" removes the template. A template the settings
  refuse is not saved, and the reason is shown in the user's language.

  Background:
    Given the allowed folder "/Users/ada/Projects"
    And the artifacts folder "/Users/ada/Documents/Kleia"

  Scenario: the user chooses a template with the file dialog
    Given no presentation template is set
    And the file dialog returns "/Users/ada/Projects/brand.potx"
    And I opened the section "Allowed folders"
    When I click "Choose…" in the row "Presentation template"
    Then the presentation template "/Users/ada/Projects/brand.potx" is saved
    And the row "Presentation template" shows "/Users/ada/Projects/brand.potx"

  Scenario: a cancelled file dialog saves nothing
    Given no presentation template is set
    And the file dialog is cancelled
    And I opened the section "Allowed folders"
    When I click "Choose…" in the row "Presentation template"
    Then no presentation template is saved

  Scenario: the user clears the template
    Given the presentation template "/Users/ada/Projects/brand.potx"
    And I opened the section "Allowed folders"
    When I click "Clear" in the row "Presentation template"
    Then the presentation template is saved empty
    And the row "Presentation template" no longer shows "/Users/ada/Projects/brand.potx"

  Scenario: a template outside the allowed folders is refused, and the reason is shown
    Given the presentation template "/Users/ada/Projects/brand.potx"
    And the file dialog returns "/Users/ada/Downloads/other.potx"
    And the settings refuse "/Users/ada/Downloads/other.potx" with the error code "settings.template_outside_folders"
    And I opened the section "Allowed folders"
    When I click "Choose…" in the row "Presentation template"
    Then the error "The template /Users/ada/Downloads/other.potx is outside your allowed folders." is shown
    And the row "Presentation template" shows "/Users/ada/Projects/brand.potx"
